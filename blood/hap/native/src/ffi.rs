// Safety contract for raw buffers and linear handles: see hearth_hap.h.
use crate::{
    callbacks as cb,
    descriptors::*,
    discovery::{Browse, Event, Multicast},
    publication, server,
};
use std::panic::{catch_unwind, AssertUnwindSafe};
type R<T = i64> = Result<T, i64>;
const BAD: i64 = -1;
const STATE: i64 = -2;
const SHORT: i64 = -3;
const DISCOVERY: i64 = -6;
const PANIC: i64 = -8;

fn guard(f: impl FnOnce() -> R) -> i64 {
    match catch_unwind(AssertUnwindSafe(f)) {
        Ok(result) => result.unwrap_or_else(|e| e),
        Err(payload) => {
            std::mem::forget(payload);
            PANIC
        }
    }
}
fn text(p: *const u8, n: u64) -> R<String> {
    if n == 0 {
        return Ok(String::new());
    }
    if p.is_null() || n > isize::MAX as u64 || (p as usize).checked_add(n as usize).is_none() {
        return Err(BAD);
    }
    let bytes = unsafe { std::slice::from_raw_parts(p, n as usize) };
    std::str::from_utf8(bytes)
        .map(str::to_owned)
        .map_err(|_| BAD)
}
fn copy(bytes: &[u8], p: *mut u8, n: u64) -> R {
    let len = bytes.len();
    if n != 0 {
        if p.is_null() || n > isize::MAX as u64 || (p as usize).checked_add(n as usize).is_none() {
            return Err(BAD);
        }
        if n < len as u64 {
            return Err(SHORT);
        }
        unsafe { std::ptr::copy_nonoverlapping(bytes.as_ptr(), p, len) }
    }
    Ok(len as i64)
}
fn put<T>(p: *mut T, n: u64, v: T) -> R {
    if p.is_null() || n != 1 || !p.is_aligned() {
        return Err(BAD);
    }
    unsafe { p.write(v) }
    Ok(0)
}
enum Handle {
    Hap(Hap),
    Mdns(Mdns),
}
fn new(h: Handle) -> u64 {
    catch_unwind(AssertUnwindSafe(|| Box::into_raw(Box::new(h)) as u64)).unwrap_or(0)
}
fn handle<'a>(id: u64) -> R<&'a mut Handle> {
    let p = id as *mut Handle;
    if id == 0 || !p.is_aligned() {
        return Err(BAD);
    }
    Ok(unsafe { &mut *p })
}
fn hap<'a>(id: u64) -> R<&'a mut Hap> {
    match handle(id)? {
        Handle::Hap(h) => Ok(h),
        _ => Err(BAD),
    }
}
fn mdns<'a>(id: u64) -> R<&'a mut Mdns> {
    match handle(id)? {
        Handle::Mdns(h) => Ok(h),
        _ => Err(BAD),
    }
}

#[path = "ffi_descriptors.rs"]
mod descriptors;
#[path = "ffi_discovery.rs"]
mod discovery;
#[path = "ffi_server.rs"]
mod serving;
#[path = "ffi_value.rs"]
mod value;
use discovery::Mdns;
use serving::Hap;
#[cfg(test)]
#[path = "ffi_tests.rs"]
mod tests;
