use super::*;
#[derive(Default)]
pub(super) struct Mdns {
    names: Vec<String>,
    browse: Option<Browse>,
    pub event: Option<Event>,
}
#[no_mangle]
pub extern "C" fn hearth_mdns_new() -> u64 {
    new(Handle::Mdns(Default::default()))
}
#[no_mangle]
pub unsafe extern "C" fn hearth_mdns_interface(h: u64, p: *const u8, n: u64) -> i64 {
    guard(|| {
        let s = mdns(h)?;
        if s.browse.is_some() {
            return Err(STATE);
        }
        s.names.push(text(p, n)?);
        Ok(0)
    })
}

pub(super) fn open(h: u64, multicast: Multicast) -> R {
    let s = mdns(h)?;
    if s.browse.is_some() {
        return Err(STATE);
    }
    let names: Vec<_> = s.names.iter().map(String::as_str).collect();
    s.browse = Some(Browse::open(&names, multicast).map_err(|_| DISCOVERY)?);
    Ok(0)
}
#[no_mangle]
pub unsafe extern "C" fn hearth_mdns_open(h: u64) -> i64 {
    guard(|| open(h, Multicast::Enabled))
}

#[no_mangle]
pub unsafe extern "C" fn hearth_mdns_read(h: u64) -> i64 {
    guard(|| {
        let s = mdns(h)?;
        s.event = None;
        s.event = s
            .browse
            .as_ref()
            .ok_or(STATE)?
            .try_next()
            .map_err(|_| DISCOVERY)?;
        Ok(match s.event {
            None => 0,
            Some(Event::Resolved { .. }) => 1,
            Some(Event::Removed { .. }) => 2,
        })
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_mdns_port(h: u64) -> i64 {
    guard(|| match &mdns(h)?.event {
        Some(Event::Resolved { port, .. }) => Ok((*port).into()),
        _ => Err(STATE),
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_mdns_count(h: u64) -> i64 {
    guard(|| match &mdns(h)?.event {
        Some(Event::Resolved { addresses, .. }) => Ok(addresses.len() as i64),
        _ => Err(STATE),
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_mdns_copy(
    h: u64,
    field: u64,
    index: u64,
    out: *mut u8,
    n: u64,
) -> i64 {
    guard(|| {
        if field != 4 && index != 0 {
            return Err(BAD);
        }
        match mdns(h)?.event.as_ref().ok_or(STATE)? {
            Event::Removed { fullname } => {
                if field == 0 {
                    copy(fullname.as_bytes(), out, n)
                } else {
                    Err(STATE)
                }
            }
            Event::Resolved {
                fullname,
                name,
                mac,
                addresses,
                api_encryption,
                ..
            } => match field {
                0 => copy(fullname.as_bytes(), out, n),
                1 => copy(name.as_bytes(), out, n),
                2 => copy(mac, out, n),
                3 => copy(api_encryption.as_deref().ok_or(-9i64)?, out, n),
                4 => copy(addresses.get(index as usize).ok_or(BAD)?.as_bytes(), out, n),
                _ => Err(BAD),
            },
        }
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_mdns_close(h: u64) -> i64 {
    guard(|| {
        mdns(h)?;
        let mut owner = unsafe { Box::from_raw(h as *mut Handle) };
        if let Handle::Mdns(s) = &mut *owner {
            if let Some(mut b) = s.browse.take() {
                b.close().map_err(|_| DISCOVERY)?;
            }
        }
        Ok(0)
    })
}
