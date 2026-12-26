use mdns_sd::{instance_name_unescaped, DaemonStatus, Error, IfKind, Receiver, Result,
    ScopedIp, ServiceDaemon, ServiceEvent, TryRecvError, UnregisterStatus};
use std::net::IpAddr;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Multicast {
    Enabled,
    Disabled,
}

const ESP: &str = "_esphomelib._tcp.local.";

pub(crate) fn filters(names: &[&str]) -> Result<Vec<IfKind>> {
    names.iter().map(|name| {
        if name.is_empty() || name.trim() != *name || name.contains(['\0', '/', '*']) {
            return Err(Error::Msg("invalid interface name".into()));
        }
        Ok(IfKind::Name((*name).into()))
    }).collect()
}

pub(crate) enum Operation {
    Browse,
    Publish(String),
}

struct Managed {
    daemon: ServiceDaemon,
    worker: std::thread::JoinHandle<()>,
}

#[derive(Default)]
pub(crate) struct Owner {
    managed: Option<Managed>,
    pub operation: Option<Operation>,
}

// Only Again guarantees the command was never queued. A wake error can
// follow successful admission, so replaying it would duplicate the command.
fn enqueue<T>(mut send: impl FnMut() -> Result<T>) -> Result<T> {
    loop {
        match send() {
            Err(Error::Again) => std::thread::sleep(std::time::Duration::from_millis(1)),
            result => return result,
        }
    }
}

impl Owner {
    pub fn open(kinds: Vec<IfKind>, multicast: Multicast) -> Result<Self> {
        let managed = match multicast {
            Multicast::Disabled => None,
            Multicast::Enabled => {
                let (daemon, worker) = ServiceDaemon::new_managed(mdns_sd::MDNS_PORT, kinds)?;
                Some(Managed { daemon, worker })
            }
        };
        Ok(Self { managed, operation: None })
    }

    pub fn daemon(&self) -> Option<&ServiceDaemon> {
        self.managed.as_ref().map(|m| &m.daemon)
    }

    pub fn close(&mut self) -> Result<()> {
        let Some(Managed { daemon: d, worker }) = self.managed.take() else { return Ok(()) };
        let stopped = match self.operation.take() {
            Some(Operation::Browse) => enqueue(|| d.stop_browse(ESP)),
            Some(Operation::Publish(name)) => enqueue(|| d.unregister(&name)).and_then(|rx| {
                match rx.recv() {
                    Ok(UnregisterStatus::OK) => Ok(()),
                    _ => Err(Error::Msg("unregister not confirmed".into())),
                }
            }),
            None => Ok(()),
        };
        let shutdown = enqueue(|| d.shutdown()).and_then(|ack| match ack.recv() {
            Ok(DaemonStatus::Shutdown) => Ok(()),
            _ => Err(Error::Msg("shutdown not confirmed".into())),
        });
        drop(d);
        worker.join().map_err(|_| Error::Msg("mDNS daemon panicked".into()))?;
        shutdown.and(stopped)
    }
}

impl Drop for Owner {
    fn drop(&mut self) {
        let _ = self.close();
    }
}

#[derive(Debug)]
pub enum Event {
    Resolved {
        fullname: String,
        name: String,
        mac: [u8; 6],
        addresses: Vec<String>,
        port: u16,
        api_encryption: Option<Vec<u8>>,
    },
    Removed { fullname: String },
}

// Scope comes only from the receiving interface index, never from zone text.
fn endpoint(ip: IpAddr, index: u32) -> Option<(IpAddr, u32)> {
    let ip = ip.to_canonical();
    if ip.is_unspecified() || ip.is_multicast() { return None; }
    if matches!(ip, IpAddr::V6(v6) if v6.is_unicast_link_local()) {
        return (index != 0).then_some((ip, index));
    }
    Some((ip, 0))
}

fn resolved(s: &mdns_sd::ResolvedService) -> Option<Event> {
    if !s.is_valid() || !s.get_primary_type().eq_ignore_ascii_case(ESP) || s.get_port() == 0 {
        return None;
    }
    let mut keys = s.get_properties().iter().filter(|p| p.key().eq_ignore_ascii_case("mac"));
    let raw = keys.next()?.val_str().trim();
    if keys.next().is_some() || !matches!(raw.matches([':', '-']).count(), 0 | 5) {
        return None;
    }
    let compact = raw.replace([':', '-'], "");
    if compact.len() != 12 || !compact.bytes().all(|b| b.is_ascii_hexdigit()) { return None; }
    let mac = compact.parse::<macaddr::MacAddr6>().ok()?;
    let mut endpoints: Vec<_> = s.get_addresses().iter().filter_map(|addr| {
        let index = match addr {
            ScopedIp::V6(v6) => v6.scope_id().index,
            ScopedIp::V4(_) => 0,
            _ => return None,
        };
        endpoint(addr.to_ip_addr(), index)
    }).collect();
    endpoints.sort_unstable();
    endpoints.dedup();
    // Keep unusable records out of the Blood consumer's bounded snapshot.
    if endpoints.is_empty() || endpoints.len() > 256 { return None; }
    let addresses = endpoints.into_iter().map(|(ip, index)| {
        if index == 0 { ip.to_string() } else { format!("{ip}%{index}") }
    }).collect();
    Some(Event::Resolved {
        fullname: s.get_fullname().into(),
        name: instance_name_unescaped(s.get_fullname()),
        mac: mac.into_array(),
        addresses,
        port: s.get_port(),
        api_encryption: s.get_property_val("api_encryption")
            .map(|value| value.unwrap_or_default().to_vec()),
    })
}

fn map(event: ServiceEvent) -> Result<Option<Event>> {
    match event {
        ServiceEvent::ServiceResolved(s) => Ok(resolved(&s)),
        ServiceEvent::ServiceRemoved(ty, fullname) if ty.eq_ignore_ascii_case(ESP) =>
            Ok(Some(Event::Removed { fullname })),
        ServiceEvent::SearchStopped(_) => Err(Error::Msg("browse stopped".into())),
        _ => Ok(None),
    }
}

pub struct Browse {
    owner: Owner,
    events: Option<Receiver<ServiceEvent>>,
}

impl Browse {
    /// Enabled with no names uses all default interfaces.
    pub fn open(names: &[&str], multicast: Multicast) -> Result<Self> {
        let mut owner = Owner::open(filters(names)?, multicast)?;
        let events = owner.daemon().map(|d| d.browse(ESP)).transpose()?;
        if events.is_some() {
            owner.operation = Some(Operation::Browse);
        }
        Ok(Self { owner, events })
    }

    /// Inspect only the current bounded backlog, even under sustained ingress.
    pub fn try_next(&self) -> Result<Option<Event>> {
        let Some(rx) = &self.events else { return Ok(None) };
        next_event(rx.len().max(1), || rx.try_recv())
    }

    pub fn close(&mut self) -> Result<()> {
        self.events = None;
        self.owner.close()
    }
}

fn next_event(limit: usize, mut receive: impl FnMut() -> std::result::Result<ServiceEvent, TryRecvError>)
    -> Result<Option<Event>>
{
    for _ in 0..limit {
        match receive() {
            Ok(raw) => if let Some(event) = map(raw)? { return Ok(Some(event)) },
            Err(TryRecvError::Empty) => break,
            Err(TryRecvError::Disconnected) => return Err(Error::Msg("browse disconnected".into())),
        }
    }
    Ok(None)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn default_interfaces_are_unrestricted() {
        assert!(filters(&[]).unwrap().is_empty());
    }

    #[test]
    fn exact_names_and_disabled_browser() {
        let kinds = filters(&["en1", "en10"]).unwrap();
        assert!(matches!(&kinds[..], [IfKind::Name(a), IfKind::Name(b)] if a=="en1" && b=="en10"));
        for bad in ["", "*", "en1 ", "en\0"] {
            assert!(filters(&[bad]).is_err());
        }
        let mut browser = Browse::open(&[], Multicast::Disabled).unwrap();
        assert!(browser.owner.daemon().is_none());
        assert!(browser.try_next().unwrap().is_none());
        browser.close().unwrap();
    }

    fn fixture(mac: &str, port: u16) -> ServiceEvent {
        let txt = [("mac", mac), ("api_encryption", "Noise_NNpsk0_25519_ChaChaPoly_SHA256")];
        let info = mdns_sd::ServiceInfo::new(ESP, "test.node", "test.local.",
            "192.0.2.1,2001:db8::1", port, &txt[..]).unwrap();
        ServiceEvent::ServiceResolved(Box::new(info.as_resolved_service()))
    }

    #[test]
    fn resolved_and_removed() {
        let Some(Event::Resolved { fullname, name, mac, addresses, port, api_encryption }) =
            map(fixture("020000000001", 6053)).unwrap() else { panic!() };
        assert_eq!(name, "test.node");
        assert_eq!(mac, [2,0,0,0,0,1]);
        assert_eq!(addresses.len(), 2);
        assert_eq!(port, 6053);
        assert_eq!(api_encryption.unwrap(), b"Noise_NNpsk0_25519_ChaChaPoly_SHA256");
        let removed = map(ServiceEvent::ServiceRemoved(ESP.into(), fullname.clone())).unwrap();
        assert!(matches!(removed, Some(Event::Removed { fullname: key }) if key == fullname));
    }

    #[test]
    fn malformed_record_does_not_hide_next_service() {
        let records = [fixture("bad", 6053), fixture("020000000001", 6053)];
        let mut pending = records.into_iter();
        let next = next_event(2, || pending.next().ok_or(TryRecvError::Empty)).unwrap();
        assert!(matches!(next, Some(Event::Resolved { mac: [2,0,0,0,0,1], .. })));
        assert!(map(fixture("020000000001", 0)).unwrap().is_none());
        assert!(next_event(1, || Ok(ServiceEvent::SearchStopped(ESP.into()))).is_err());
        assert!(next_event(1, || Err(TryRecvError::Disconnected)).is_err());
    }

    #[test]
    fn wire_txt_preserves_mac_ambiguity_and_first_value_for_other_keys() {
        let normal = mdns_sd::TxtProperties::from(&b"\x10Mac=020000000001\x05key=a\x05KEY=b"[..]);
        assert_eq!(normal.len(), 2);
        assert_eq!(normal.get_property_val_str("mac"), Some("020000000001"));
        assert_eq!(normal.get_property_val_str("key"), Some("a"));

        let raw = &b"\x10mac=020000000001\x10MAC=020000000002"[..];
        let decoded = mdns_sd::TxtProperties::from(raw);
        assert_eq!(decoded.iter().filter(|p| p.key().eq_ignore_ascii_case("mac")).count(), 2);
        let ServiceEvent::ServiceResolved(mut service) = fixture("020000000001", 6053) else { panic!() };
        service.txt_properties = decoded;
        assert!(resolved(&service).is_none());
    }

    #[test]
    fn duplicate_mac_and_unusable_endpoints_are_skipped() {
        let txt = vec![mdns_sd::TxtProperty::from(("mac", "020000000001")),
            mdns_sd::TxtProperty::from(("MAC", "020000000002"))];
        let info = mdns_sd::ServiceInfo::new(ESP, "node", "test.local.", "192.0.2.1", 6053, txt).unwrap();
        assert!(resolved(&info.as_resolved_service()).is_none());
        let txt = [("mac", "02:00:00:00:00:01")];
        let info = mdns_sd::ServiceInfo::new(ESP, "node", "test.local.", "fe80::1,::ffff:0.0.0.0", 6053, &txt[..]).unwrap();
        assert!(resolved(&info.as_resolved_service()).is_none());
        let link = "fe80::1".parse().unwrap();
        assert_eq!(endpoint(link, 7), Some((link, 7)));
    }

    #[test]
    fn usable_addresses_in_numeric_order() {
        let txt = [("mac", "020000000001")];
        let info = mdns_sd::ServiceInfo::new(ESP, "node", "test.local.",
            "2001:db8::10,192.0.2.10,::,0.0.0.0,ff02::1,224.0.0.1,fe80::1,192.0.2.2,2001:db8::2,::ffff:192.0.2.2",
            6053, &txt[..]).unwrap();
        let raw = ServiceEvent::ServiceResolved(Box::new(info.as_resolved_service()));
        let Some(Event::Resolved { addresses, .. }) = map(raw).unwrap() else { panic!() };
        assert_eq!(addresses, ["192.0.2.2", "192.0.2.10", "2001:db8::2", "2001:db8::10"]);
    }
}
