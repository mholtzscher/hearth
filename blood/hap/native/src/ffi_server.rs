use super::*;
use cb::{Answer, Status};
use publication::Update;
#[derive(Default)]
pub(super) struct Hap {
    pub build: Option<descriptors::Build>,
    running: Option<server::Running>,
    pub request: Option<cb::Request>,
    pub cache: Option<Option<Scalar>>,
}
impl Hap {
    fn running(&mut self) -> R<&mut server::Running> {
        self.running.as_mut().ok_or(STATE)
    }
}
fn invalid(e: Error) -> i64 {
    match e {
        Error::UnknownCharacteristic(..) => -70409,
        Error::WriteOnly => -70405,
        _ => -70410,
    }
}
fn failure(e: server::Error) -> i64 {
    match e {
        server::Error::Io(_) => -4,
        server::Error::Descriptor(e) => invalid(e),
        server::Error::Hap(_) => -5,
        server::Error::Discovery(_) => DISCOVERY,
        server::Error::Owner => -7,
    }
}
fn publish_error(e: publication::Error) -> i64 {
    match e {
        publication::Error::Invalid(e) => invalid(e),
        publication::Error::Busy => -70403,
        publication::Error::Stopped => -7,
    }
}
#[no_mangle]
pub extern "C" fn hearth_hap_new() -> u64 {
    new(Handle::Hap(Hap {
        build: Some(Default::default()),
        ..Default::default()
    }))
}
pub(super) fn start(
    h: u64,
    dir: String,
    listen: String,
    name: String,
    pin: String,
    setup: String,
    multicast: Multicast,
) -> R {
    let s = hap(h)?;
    let listen = listen.parse().map_err(|_| BAD)?;
    let mut digits: [u8; 8] = pin.as_bytes().try_into().map_err(|_| BAD)?;
    for d in &mut digits {
        if !d.is_ascii_digit() {
            return Err(BAD);
        }
        *d -= b'0';
    }
    let b = s.build.take().ok_or(STATE)?;
    let options = server::Options {
        directory: dir.into(),
        listen,
        name,
        pin: digits,
        setup_id: setup,
        interfaces: b.interfaces,
        multicast,
    };
    s.running = Some(server::start(options, b.devices).map_err(failure)?);
    Ok(0)
}
#[no_mangle]
pub unsafe extern "C" fn hearth_hap_start(
    h: u64,
    dir: *const u8,
    dn: u64,
    listen: *const u8,
    ln: u64,
    name: *const u8,
    nn: u64,
    pin: *const u8,
    pn: u64,
    setup: *const u8,
    sn: u64,
) -> i64 {
    guard(|| {
        start(
            h,
            text(dir, dn)?,
            text(listen, ln)?,
            text(name, nn)?,
            text(pin, pn)?,
            text(setup, sn)?,
            Multicast::Enabled,
        )
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_close(h: u64) -> i64 {
    guard(|| {
        hap(h)?;
        let mut owner = unsafe { Box::from_raw(h as *mut Handle) };
        if let Handle::Hap(s) = &mut *owner {
            if let Some(r) = s.running.take() {
                r.shutdown().map_err(failure)?;
            }
        }
        Ok(0)
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_active(h: u64) -> i64 {
    guard(|| Ok(hap(h)?.running()?.active() as i64))
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_controllers(h: u64) -> i64 {
    guard(|| Ok(hap(h)?.running()?.controller_count().map_err(failure)? as i64))
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_configuration(h: u64) -> i64 {
    guard(|| Ok(hap(h)?.running()?.identity().configuration.into()))
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_device_id(h: u64, out: *mut u8, n: u64) -> i64 {
    guard(|| copy(&hap(h)?.running()?.identity().device_id, out, n))
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_address(h: u64, out: *mut u8, n: u64) -> i64 {
    guard(|| {
        copy(
            hap(h)?.running()?.identity().address.to_string().as_bytes(),
            out,
            n,
        )
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_cached(h: u64, aid: u64, iid: u64) -> i64 {
    guard(|| {
        let s = hap(h)?;
        s.cache = None;
        s.cache = Some(s.running()?.cached(aid, iid).map_err(publish_error)?);
        Ok(0)
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_publish(
    h: u64,
    aid: u64,
    iid: u64,
    tag: u64,
    bits: u64,
    f: f64,
    p: *const u8,
    n: u64,
) -> i64 {
    guard(|| {
        let update = Update::State(value::scalar(tag, bits, f, p, n)?);
        Ok(hap(h)?
            .running()?
            .publish(aid, iid, update)
            .map_err(publish_error)? as i64)
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_restore(
    h: u64,
    aid: u64,
    iid: u64,
    tag: u64,
    bits: u64,
    f: f64,
    p: *const u8,
    n: u64,
) -> i64 {
    guard(|| {
        let update = Update::Restore(value::scalar(tag, bits, f, p, n)?);
        Ok(hap(h)?
            .running()?
            .publish(aid, iid, update)
            .map_err(publish_error)? as i64)
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_button(h: u64, aid: u64, iid: u64, event: u64) -> i64 {
    guard(|| {
        let update = Update::Button(event.try_into().map_err(|_| BAD)?);
        Ok(hap(h)?
            .running()?
            .publish(aid, iid, update)
            .map_err(publish_error)? as i64)
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_take(h: u64) -> i64 {
    guard(|| {
        let s = hap(h)?;
        if let Some(id) = s.request.as_ref().map(|r| r.id) {
            if s.running()?.is_live(id) {
                return Err(-70403);
            }
        }
        s.request = s.running()?.take();
        Ok(match s.request.as_ref().map(|r| &r.operation) {
            None => 0,
            Some(cb::Operation::Read) => 1,
            Some(cb::Operation::Write(_)) => 2,
        })
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_request(h: u64, field: u64, out: *mut u64, n: u64) -> i64 {
    guard(|| {
        let r = hap(h)?.request.as_ref().ok_or(STATE)?;
        put(
            out,
            n,
            match field {
                0 => r.id,
                1 => r.aid,
                2 => r.iid,
                _ => return Err(BAD),
            },
        )
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_live(h: u64, id: u64) -> i64 {
    guard(|| Ok(hap(h)?.running()?.is_live(id) as i64))
}

fn answer(h: u64, id: u64, reply: Result<Answer, Status>) -> R {
    let s = hap(h)?;
    let r = s.request.as_ref().ok_or(STATE)?;
    if r.id != id {
        return Err(STATE);
    }
    match (&r.operation, &reply) {
        (cb::Operation::Read, Ok(Answer::Written))
        | (cb::Operation::Write(_), Ok(Answer::Value(_))) => return Err(BAD),
        _ => {}
    }
    s.request = None;
    if s.running()?.answer(id, reply) {
        Ok(0)
    } else {
        Err(-70408)
    }
}
#[no_mangle]
pub unsafe extern "C" fn hearth_hap_reply(
    h: u64,
    id: u64,
    tag: u64,
    bits: u64,
    f: f64,
    p: *const u8,
    n: u64,
) -> i64 {
    guard(|| {
        answer(
            h,
            id,
            Ok(Answer::Value(value::callback(tag, bits, f, p, n)?)),
        )
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_written(h: u64, id: u64) -> i64 {
    guard(|| answer(h, id, Ok(Answer::Written)))
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_fail(h: u64, id: u64, status: i64) -> i64 {
    guard(|| {
        answer(
            h,
            id,
            Err(match status {
                -70402 => Status::Communication,
                -70403 => Status::Busy,
                -70408 => Status::Timeout,
                -70409 => Status::Missing,
                -70410 => Status::Invalid,
                _ => return Err(BAD),
            }),
        )
    })
}
