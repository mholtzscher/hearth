use super::{descriptors::*, discovery::*, serving::*, value::*, *};
use std::{
    net::{TcpListener, TcpStream},
    ptr::{null, null_mut},
};
#[test]
fn lifecycle_and_bounds() {
    unsafe {
        assert_eq!(hearth_hap_close(0), BAD);
        let h = hearth_hap_new();
        assert_eq!(hearth_mdns_close(h), BAD);
        assert_eq!(hearth_hap_controllers(h), STATE);
        assert_eq!(hearth_hap_link(h, 1), STATE);
        assert_eq!(hearth_hap_interface(h, null(), 1), BAD);
        assert_eq!(hearth_hap_interface(h, [255].as_ptr(), 1), BAD);
        assert_eq!(hearth_hap_interface(h, b"x".as_ptr(), u64::MAX), BAD);
        assert_eq!(
            hearth_hap_start(h, null(), 0, null(), 0, null(), 0, null(), 0, null(), 0),
            BAD
        );
        assert_eq!(hearth_hap_accessory(h, 1), 0);
        assert_eq!(hearth_hap_service(h, 1, b"43".as_ptr(), 2, 0), 0);
        assert_eq!(
            hearth_hap_property(h, 2, b"25".as_ptr(), 2, u64::MAX, 7, 0, -1),
            BAD
        );
        assert_eq!(hearth_hap_property(h, 2, b"25".as_ptr(), 2, 0, 7, 0, -1), 0);
        assert_eq!(hearth_hap_attribute(h, 0, 4, 0, f64::NAN, null(), 0), BAD);
        assert_eq!(hearth_hap_attribute(h, 0, 1, 2, 0., null(), 0), BAD);
        assert_eq!(hearth_hap_close(h), 0);
    }
}
#[test]
fn private_loopback_cache_events_and_join() {
    let path =
        std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join(uuid::Uuid::new_v4().to_string());
    unsafe {
        let h = hearth_hap_new();
        assert_eq!(hearth_hap_accessory(h, 1), 0);
        for (iid, svc, prop, fmt, perm) in [(1, b"43", b"25", 0, 7), (3, b"89", b"73", 1, 5)] {
            assert_eq!(hearth_hap_service(h, iid, svc.as_ptr(), 2, 0), 0);
            assert_eq!(
                hearth_hap_property(h, iid + 1, prop.as_ptr(), 2, fmt, perm, 0, -1),
                0
            );
            if iid == 1 {
                assert_eq!(hearth_hap_attribute(h, 0, 1, 0, 0., null(), 0), 0)
            }
        }
        assert_eq!(
            start(
                h,
                path.to_str().unwrap().into(),
                "127.0.0.1:0".into(),
                "Test Bridge".into(),
                "02345678".into(),
                "ABC1".into(),
                Multicast::Disabled
            ),
            Ok(0)
        );
        assert_eq!(hearth_hap_active(h), 1);
        assert_eq!(hearth_hap_accessory(h, 2), STATE);
        assert_eq!(hearth_hap_controllers(h), 0);
        assert_eq!(hearth_hap_device_id(h, null_mut(), 0), 6);
        let len = hearth_hap_address(h, null_mut(), 0);
        let mut buf = vec![0; len as usize];
        assert_eq!(hearth_hap_address(h, buf.as_mut_ptr(), 1), SHORT);
        assert_eq!(buf[0], 0);
        assert_eq!(hearth_hap_address(h, buf.as_mut_ptr(), len as u64), len);
        let addr = String::from_utf8(buf).unwrap();
        let peer = TcpStream::connect(&addr).unwrap();
        assert_eq!(hearth_hap_take(h), 0);
        assert_eq!(hearth_hap_written(h, 1), STATE);
        assert_eq!(hearth_hap_cached(h, 1, 9), -70409);
        for change in [1, 0] {
            assert_eq!(hearth_hap_publish(h, 1, 2, 1, 1, 0., null(), 0), change);
            assert_eq!(hearth_hap_button(h, 1, 4, 1), 1);
        }
        assert_eq!(hearth_hap_restore(h, 1, 2, 1, 1, 0., null(), 0), 1);
        assert_eq!(hearth_hap_restore(h, 1, 4, 2, 1, 0., null(), 0), -70410);
        assert_eq!(hearth_hap_restore(h, 1, 2, 2, 1, 0., null(), 0), -70410);
        assert_eq!(hearth_hap_button(h, 1, 4, 3), -70410);
        assert_eq!(hearth_hap_cached(h, 1, 2), 0);
        let mut v = 0;
        assert_eq!(hearth_hap_bits(h, 0, &mut v, 1), 0);
        assert_eq!(v, 1);
        assert_eq!(hearth_hap_cached(h, 1, 4), 0);
        assert_eq!(hearth_hap_tag(h, 0), 0);
        assert_eq!(hearth_hap_close(h), 0);
        drop(peer);
        drop(TcpListener::bind(addr).unwrap());
    }
    std::fs::remove_dir_all(path).unwrap();
}
#[test]
fn disabled_browser_and_snapshots() {
    unsafe {
        let h = hearth_mdns_new();
        assert_eq!(hearth_mdns_read(h), STATE);
        assert_eq!(open(h, Multicast::Disabled), Ok(0));
        assert_eq!(hearth_mdns_read(h), 0);
        mdns(h).unwrap().event = Some(Event::Resolved {
            fullname: "abc".into(),
            name: "é".into(),
            mac: [0; 6],
            addresses: vec!["192.0.2.2".into(), "fe80::1%7".into()],
            port: 6053,
            api_encryption: None,
        });
        assert_eq!(hearth_mdns_port(h), 6053);
        assert_eq!(hearth_mdns_count(h), 2);
        let mut scoped = [0; 9];
        assert_eq!(hearth_mdns_copy(h, 4, 1, scoped.as_mut_ptr(), 9), 9);
        assert_eq!(&scoped, b"fe80::1%7");
        assert_eq!(hearth_mdns_copy(h, 1, 0, null_mut(), 0), 2);
        assert_eq!(hearth_mdns_copy(h, 3, 0, null_mut(), 0), -9);
        assert_eq!(hearth_mdns_copy(h, 4, u64::MAX, null_mut(), 0), BAD);
        assert_eq!(hearth_mdns_read(h), 0);
        assert_eq!(hearth_mdns_port(h), STATE);
        assert_eq!(hearth_mdns_close(h), 0);
    }
}
#[test]
fn write_and_cached_snapshots_are_independent() {
    unsafe {
        let h = hearth_hap_new();
        let s = hap(h).unwrap();
        s.cache = Some(Some(Scalar::Float(1.25)));
        s.request = Some(cb::Request {
            id: 9,
            aid: 1,
            iid: 2,
            operation: cb::Operation::Write(cb::Scalar::Int(-12)),
        });
        let mut f = 0.;
        let mut bits = 0;
        assert_eq!(hearth_hap_float(h, 0, &mut f, 1), 0);
        assert_eq!(f, 1.25);
        assert_eq!(hearth_hap_bits(h, 1, &mut bits, 1), 0);
        assert_eq!(bits as i64, -12);
        assert_eq!(hearth_hap_reply(h, 9, 0, 0, 0., null(), 0), BAD);
        assert_eq!(hearth_hap_request(h, 0, &mut bits, 1), 0);
        assert_eq!(bits, 9);
        assert_eq!(hearth_hap_close(h), 0);
    }
}

#[test]
fn empty_descriptors_fail_before_bind_and_release_owner() {
    let h = hearth_hap_new();
    let addr = b"127.0.0.1:0";
    unsafe {
        assert_eq!(
            hearth_hap_start(
                h,
                b"unused".as_ptr(),
                6,
                addr.as_ptr(),
                addr.len() as u64,
                b"Test".as_ptr(),
                4,
                b"02345678".as_ptr(),
                8,
                b"ABC1".as_ptr(),
                4
            ),
            -70410
        );
        assert_eq!(hearth_hap_controllers(h), STATE);
        assert_eq!(hearth_hap_close(h), 0);
    }
}
