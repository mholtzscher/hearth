use super::*;
pub(super) fn scalar(tag: u64, bits: u64, f: f64, p: *const u8, n: u64) -> R<Option<Scalar>> {
    if tag != 5 && n != 0 {
        return Err(BAD);
    }
    Ok(Some(match tag {
        0 => return Ok(None),
        1 if bits <= 1 => Scalar::Bool(bits != 0),
        2 => Scalar::UInt(bits),
        3 => Scalar::Int((bits as i64).try_into().map_err(|_| BAD)?),
        4 if f.is_finite() => Scalar::Float(f),
        5 => Scalar::Text(text(p, n)?),
        _ => return Err(BAD),
    }))
}
pub(super) fn callback(tag: u64, bits: u64, f: f64, p: *const u8, n: u64) -> R<cb::Scalar> {
    if tag == 3 && n == 0 {
        return Ok(cb::Scalar::Int(bits as i64));
    }
    Ok(match scalar(tag, bits, f, p, n)? {
        None => cb::Scalar::Null,
        Some(Scalar::Bool(v)) => cb::Scalar::Bool(v),
        Some(Scalar::UInt(v)) => cb::Scalar::Int(v.try_into().map_err(|_| BAD)?),
        Some(Scalar::Float(v)) => cb::Scalar::Float(v),
        Some(Scalar::Text(v)) => cb::Scalar::Text(v),
        _ => return Err(BAD),
    })
}
enum View<'a> {
    Null,
    Bool(bool),
    UInt(u64),
    Int(i64),
    Float(f64),
    Text(&'a str),
}
fn view<'a>(h: u64, source: u64) -> R<View<'a>> {
    let s = hap(h)?;
    Ok(match source {
        0 => match s.cache.as_ref().ok_or(STATE)? {
            None => View::Null,
            Some(Scalar::Bool(v)) => View::Bool(*v),
            Some(Scalar::UInt(v)) => View::UInt(*v),
            Some(Scalar::Int(v)) => View::Int((*v).into()),
            Some(Scalar::Float(v)) => View::Float(*v),
            Some(Scalar::Text(v)) => View::Text(v),
        },
        1 => match &s.request.as_ref().ok_or(STATE)?.operation {
            cb::Operation::Read => return Err(STATE),
            cb::Operation::Write(v) => match v {
                cb::Scalar::Null => View::Null,
                cb::Scalar::Bool(v) => View::Bool(*v),
                cb::Scalar::Int(v) => View::Int(*v),
                cb::Scalar::Float(v) => View::Float(*v),
                cb::Scalar::Text(v) => View::Text(v),
            },
        },
        _ => return Err(BAD),
    })
}
#[no_mangle]
pub unsafe extern "C" fn hearth_hap_tag(h: u64, source: u64) -> i64 {
    guard(|| {
        Ok(match view(h, source)? {
            View::Null => 0,
            View::Bool(_) => 1,
            View::UInt(_) => 2,
            View::Int(_) => 3,
            View::Float(_) => 4,
            View::Text(_) => 5,
        })
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_bits(h: u64, source: u64, out: *mut u64, n: u64) -> i64 {
    guard(|| {
        put(
            out,
            n,
            match view(h, source)? {
                View::Bool(v) => v as u64,
                View::UInt(v) => v,
                View::Int(v) => v as u64,
                _ => return Err(STATE),
            },
        )
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_float(h: u64, source: u64, out: *mut f64, n: u64) -> i64 {
    guard(|| match view(h, source)? {
        View::Float(v) => put(out, n, v),
        _ => Err(STATE),
    })
}

#[no_mangle]
pub unsafe extern "C" fn hearth_hap_text(h: u64, source: u64, out: *mut u8, n: u64) -> i64 {
    guard(|| match view(h, source)? {
        View::Text(v) => copy(v.as_bytes(), out, n),
        _ => Err(STATE),
    })
}
