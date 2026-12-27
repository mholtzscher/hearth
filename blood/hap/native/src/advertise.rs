use crate::discovery::{filters, Multicast, Operation, Owner};
use base64::{engine::general_purpose::STANDARD, Engine};
use mdns_sd::{Error, IfKind, Result, ServiceInfo};
use sha2::{Digest, Sha512};

pub struct Hap {
    pub name: String,
    pub id: [u8; 6],
    pub setup_id: String,
    pub configuration: u16,
    pub category: u16,
    pub port: u16,
    pub paired: bool,
    pub mfi: bool,
}

impl Hap {
    fn descriptor(&self, kinds: &[IfKind], paired: bool) -> Result<ServiceInfo> {
        if self.name.trim().is_empty() || self.name.len() > 63 || self.name.contains(char::is_control)
            || self.setup_id.len() != 4 || !self.setup_id.bytes().all(|b| b.is_ascii_uppercase() || b.is_ascii_digit())
            || self.configuration == 0 || self.category == 0 || self.port == 0 {
            return Err(Error::Msg("invalid HAP descriptor".into()));
        }
        let id = self.id.map(|byte| format!("{byte:02X}")).join(":");
        let host = format!("{}.local.", id.replace(':', ""));
        let digest = Sha512::digest(format!("{}{id}", self.setup_id).as_bytes());
        let txt = [
            ("pv", "1.0".to_owned()), ("id", id), ("c#", self.configuration.to_string()),
            ("s#", "1".into()), ("sf", u8::from(!paired).to_string()),
            ("ff", u8::from(self.mfi).to_string()), ("md", self.name.clone()),
            ("ci", self.category.to_string()), ("sh", STANDARD.encode(&digest[..4])),
        ];
        let mut info = ServiceInfo::new("_hap._tcp.local.", &self.name.replace(' ', "_"),
            &host, (), self.port, &txt[..])?.enable_addr_auto();
        if !kinds.is_empty() {
            info.set_interfaces(kinds.to_vec());
        }
        Ok(info)
    }
}

pub struct Advertiser {
    owner: Owner,
    hap: Hap,
    kinds: Vec<IfKind>,
}

impl Advertiser {
    /// Enabled with no names uses all default interfaces.
    pub fn open(hap: Hap, names: &[&str], multicast: Multicast) -> Result<Self> {
        let kinds = filters(names)?;
        let info = hap.descriptor(&kinds, hap.paired)?;
        let mut owner = Owner::open(kinds.clone(), multicast)?;
        if let Some(d) = owner.daemon() {
            let name = info.get_fullname().to_owned();
            d.register(info)?;
            owner.operation = Some(Operation::Publish(name));
        }
        Ok(Self { owner, hap, kinds })
    }

    pub fn refresh(&mut self, paired: bool) -> Result<()> {
        if let Some(d) = self.owner.daemon() {
            d.register(self.hap.descriptor(&self.kinds, paired)?)?;
        }
        self.hap.paired = paired;
        Ok(())
    }

    pub fn close(&mut self) -> Result<()> {
        self.owner.close()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn fixture() -> Hap {
        Hap { name: "Test Bridge".into(), id: [2,0,0,0,0,1], setup_id: "ABCD".into(),
            configuration: 7, category: 2, port: 12345, paired: false, mfi: false }
    }

    #[test]
    fn pairing_changes_status_only() {
        for paired in [false, true] {
            let info = fixture().descriptor(&[], paired).unwrap();
            assert_eq!(info.get_fullname(), "Test_Bridge._hap._tcp.local.");
            assert_eq!(info.get_hostname(), "020000000001.local.");
            for (key, value) in [("pv","1.0"), ("id","02:00:00:00:00:01"), ("c#","7"),
                ("s#","1"), ("sf",if paired {"0"} else {"1"}), ("ff","0"),
                ("md","Test Bridge"), ("ci","2"), ("sh","On98Tw==")] {
                assert_eq!(info.get_property_val_str(key), Some(value), "{key}");
            }
        }
    }

    #[test]
    fn invalid_or_disabled() {
        let mut hap = fixture();
        hap.port = 0;
        assert!(hap.descriptor(&[], false).is_err());
        let mut hap = fixture();
        hap.setup_id.clear();
        assert!(hap.descriptor(&[], false).is_err());
        let mut ad = Advertiser::open(fixture(), &["en1"], Multicast::Disabled).unwrap();
        assert!(ad.owner.daemon().is_none());
        ad.refresh(true).unwrap();
        ad.close().unwrap();
    }
}
