use super::*;
#[derive(Default)]
pub(super) struct Build {
    pub devices: Vec<server::Descriptor>,
    pub interfaces: Vec<String>,
}
impl Build {
    fn device(&mut self) -> R<&mut server::Descriptor> {
        self.devices.last_mut().ok_or(STATE)
    }
    fn service(&mut self) -> R<&mut Service> {
        self.device()?.services.last_mut().ok_or(STATE)
    }
    fn property(&mut self) -> R<&mut Property> {
        self.service()?.properties.last_mut().ok_or(STATE)
    }
}
fn build<'a>(h: u64) -> R<&'a mut Build> {
    hap(h)?.build.as_mut().ok_or(STATE)
}
#[no_mangle]
pub unsafe extern "C" fn hearth_hap_interface(h: u64, p: *const u8, n: u64) -> i64 {
    guard(|| {
        build(h)?.interfaces.push(text(p, n)?);
        Ok(0)
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_accessory(h: u64, aid: u64) -> i64 {
    guard(|| {
        if aid == 0 {
            return Err(BAD);
        }
        build(h)?.devices.push(server::Descriptor {
            aid,
            services: vec![],
        });
        Ok(0)
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_service(
    h: u64,
    iid: u64,
    code: *const u8,
    n: u64,
    flags: u64,
) -> i64 {
    guard(|| {
        if iid == 0 || flags > 3 {
            return Err(BAD);
        }
        build(h)?.device()?.services.push(Service {
            iid,
            code: text(code, n)?,
            primary: flags & 1 != 0,
            hidden: flags & 2 != 0,
            ..Default::default()
        });
        Ok(0)
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_link(h: u64, iid: u64) -> i64 {
    guard(|| {
        if iid == 0 {
            return Err(BAD);
        }
        build(h)?.service()?.linked.push(iid);
        Ok(0)
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_property(
    h: u64,
    iid: u64,
    code: *const u8,
    n: u64,
    format: u64,
    permissions: u64,
    unit: u64,
    max_len: i64,
) -> i64 {
    guard(|| {
        if iid == 0 || permissions > 127 {
            return Err(BAD);
        }
        let format = *[
            Format::Bool,
            Format::UInt8,
            Format::UInt16,
            Format::UInt32,
            Format::UInt64,
            Format::Int32,
            Format::Float,
            Format::String,
            Format::Data,
            Format::Tlv8,
        ]
        .get(format as usize)
        .ok_or(BAD)?;
        let perms = [
            Perm::PairedRead,
            Perm::PairedWrite,
            Perm::Events,
            Perm::AdditionalAuthorization,
            Perm::TimedWrite,
            Perm::Hidden,
            Perm::WriteResponse,
        ]
        .into_iter()
        .enumerate()
        .filter_map(|(i, v)| (permissions & (1 << i) != 0).then_some(v))
        .collect();
        let unit = *[
            None,
            Some(Unit::Celsius),
            Some(Unit::Fahrenheit),
            Some(Unit::Percentage),
            Some(Unit::ArcDegrees),
            Some(Unit::Lux),
            Some(Unit::Seconds),
            Some(Unit::PartsPerMillion),
            Some(Unit::MicrogramsPerCubicMeter),
        ]
        .get(unit as usize)
        .ok_or(BAD)?;
        let max_len = if max_len == -1 {
            None
        } else {
            Some(max_len.try_into().map_err(|_| BAD)?)
        };
        build(h)?.service()?.properties.push(Property {
            iid,
            code: text(code, n)?,
            format,
            perms,
            unit,
            max_len,
            ..Default::default()
        });
        Ok(0)
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_description(h: u64, p: *const u8, n: u64) -> i64 {
    guard(|| {
        build(h)?.property()?.description = Some(text(p, n)?);
        Ok(0)
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_attribute(
    h: u64,
    field: u64,
    tag: u64,
    bits: u64,
    f: f64,
    p: *const u8,
    n: u64,
) -> i64 {
    guard(|| {
        let v = value::scalar(tag, bits, f, p, n)?;
        let prop = build(h)?.property()?;
        match field {
            0 => prop.value = v,
            1 => prop.min = v,
            2 => prop.max = v,
            3 => prop.step = v,
            4 => prop.valid.push(v.ok_or(BAD)?),
            _ => return Err(BAD),
        }
        Ok(0)
    })
}
