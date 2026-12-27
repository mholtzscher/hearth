pub use crate::characteristic::Cache;
use crate::{characteristic::Reading, descriptors::{short_type, Error, Service}};
use hap::{accessory::HapAccessory, characteristic::{Characteristic, HapCharacteristic}, service::HapService, HapType};
use serde::Serialize;
use std::collections::HashSet;

#[derive(Serialize)]
pub struct Accessory {
    aid: u64,
    services: Vec<DynamicService>,
}

#[derive(Serialize)]
struct DynamicService {
    iid: u64,
    #[serde(rename = "type")]
    kind: HapType,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    primary: bool,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    hidden: bool,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    linked: Vec<u64>,
    characteristics: Vec<Characteristic<Reading>>,
}

impl Accessory {
    pub fn new(aid: u64, services: Vec<Service>) -> Result<(Self, Cache), Error> {
        if aid == 0 { return Err(Error::InvalidId(aid)); }
        let mut ids = HashSet::new();
        let mut cache = Cache::default();
        cache.aid = aid;
        let mut built = Vec::with_capacity(services.len());
        for s in &services {
            if s.iid == 0 || !ids.insert(s.iid) { return Err(Error::InvalidId(s.iid)); }
        }
        for s in &services {
            for &id in &s.linked {
                if id == s.iid || !ids.contains(&id) { return Err(Error::InvalidLink(id)); }
            }
        }
        for s in services {
            let mut characteristics = Vec::with_capacity(s.properties.len());
            for p in s.properties {
                if p.iid == 0 || !ids.insert(p.iid) { return Err(Error::InvalidId(p.iid)); }
                characteristics.push(cache.build(p)?);
            }
            built.push(DynamicService {
                iid: s.iid, kind: short_type(&s.code)?, primary: s.primary,
                hidden: s.hidden, linked: s.linked, characteristics,
            });
        }
        Ok((Self { aid, services: built }, cache))
    }
}

impl HapAccessory for Accessory {
    fn get_id(&self) -> u64 { self.aid }
    fn set_id(&mut self, id: u64) { self.aid = id; }
    fn get_service(&self, kind: HapType) -> Option<&dyn HapService> {
        self.services.iter().find(|s| s.kind == kind).map(|s| s as &dyn HapService)
    }
    fn get_mut_service(&mut self, kind: HapType) -> Option<&mut dyn HapService> {
        self.services.iter_mut().find(|s| s.kind == kind).map(|s| s as &mut dyn HapService)
    }
    fn get_services(&self) -> Vec<&dyn HapService> {
        self.services.iter().map(|s| s as &dyn HapService).collect()
    }
    fn get_mut_services(&mut self) -> Vec<&mut dyn HapService> {
        self.services.iter_mut().map(|s| s as &mut dyn HapService).collect()
    }
}

impl HapService for DynamicService {
    fn get_id(&self) -> u64 { self.iid }
    fn set_id(&mut self, id: u64) { self.iid = id; }
    fn get_type(&self) -> HapType { self.kind }
    fn set_type(&mut self, kind: HapType) { self.kind = kind; }
    fn get_hidden(&self) -> bool { self.hidden }
    fn set_hidden(&mut self, hidden: bool) { self.hidden = hidden; }
    fn get_primary(&self) -> bool { self.primary }
    fn set_primary(&mut self, primary: bool) { self.primary = primary; }
    fn get_linked_services(&self) -> Vec<u64> { self.linked.clone() }
    fn set_linked_services(&mut self, ids: Vec<u64>) { self.linked = ids; }
    fn get_characteristic(&self, kind: HapType) -> Option<&dyn HapCharacteristic> {
        self.characteristics.iter().find(|c| c.get_type() == kind).map(|c| c as &dyn HapCharacteristic)
    }
    fn get_mut_characteristic(&mut self, kind: HapType) -> Option<&mut dyn HapCharacteristic> {
        self.characteristics.iter_mut().find(|c| c.get_type() == kind).map(|c| c as &mut dyn HapCharacteristic)
    }
    fn get_characteristics(&self) -> Vec<&dyn HapCharacteristic> {
        self.characteristics.iter().map(|c| c as &dyn HapCharacteristic).collect()
    }
    fn get_mut_characteristics(&mut self) -> Vec<&mut dyn HapCharacteristic> {
        self.characteristics.iter_mut().map(|c| c as &mut dyn HapCharacteristic).collect()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::descriptors::{Format, Perm::*, Property, Scalar::*, Unit};
    use serde_json::{json, to_value};

    #[test]
    fn cached_read_only_and_constraints() {
        let (accessory, cache) = Accessory::new(417, vec![
            Service { iid: 300, code: "8A".into(), primary: true, linked: vec![900],
                properties: vec![Property {
                    iid: 322, code: "11".into(), format: Format::Float, perms: vec![PairedRead, Events],
                    unit: Some(Unit::Celsius), min: Some(Float(-40.0)), max: Some(Float(100.0)),
                    step: Some(Float(0.1)), value: Some(Float(20.0)), ..Default::default()
                }], ..Default::default() },
            Service { iid: 900, code: "96".into(), properties: vec![Property {
                iid: 945, code: "79".into(), format: Format::UInt8, perms: vec![PairedRead, Events],
                valid: vec![UInt(0), UInt(1)], value: Some(UInt(1)), ..Default::default()
            }], ..Default::default() },
        ]).unwrap();
        let dynamic: &dyn HapAccessory = &accessory;
        assert_eq!(to_value(dynamic).unwrap()["services"][0]["characteristics"][0]["value"], 20.0);
        cache.clone().update(417, 322, Some(Float(21.375))).unwrap();
        assert_eq!(to_value(dynamic).unwrap(), json!({"aid":417,"services":[
            {"iid":300,"type":"8A","primary":true,"linked":[900],"characteristics":[
                {"iid":322,"type":"11","format":"float","perms":["pr","ev"],"unit":"celsius",
                 "minValue":-40.0,"maxValue":100.0,"minStep":0.1,"value":21.375}]},
            {"iid":900,"type":"96","characteristics":[
                {"iid":945,"type":"79","format":"uint8","perms":["pr","ev"],"valid-values":[0,1],"value":1}]}
        ]}));
        assert_eq!(cache.update(417, 945, Some(UInt(256))), Err(Error::InvalidValue));
        assert_eq!(cache.read(417, 945), Ok(Some(UInt(1))));
        assert_eq!(cache.read(418, 945), Err(Error::UnknownCharacteristic(418, 945)));
        assert_eq!(cache.update(417, 999, None), Err(Error::UnknownCharacteristic(417, 999)));
    }

    #[test]
    fn null_button_and_write_only_identify() {
        let (a, cache) = Accessory::new(20, vec![
            Service { iid: 1, code: "3E".into(), properties: vec![Property {
                iid: 2, code: "14".into(), format: Format::Bool, perms: vec![PairedWrite], ..Default::default()
            }], ..Default::default() },
            Service { iid: 500, code: "89".into(), properties: vec![Property {
                iid: 549, code: "73".into(), format: Format::UInt8, perms: vec![PairedRead, Events],
                valid: vec![UInt(0), UInt(2)], ..Default::default()
            }], ..Default::default() },
        ]).unwrap();
        assert_eq!(cache.read(20, 2), Err(Error::WriteOnly));
        for _ in 0..2 {
            cache.update(20, 549, None).unwrap();
            let data = to_value(&a).unwrap();
            assert!(data["services"][0]["characteristics"][0].get("value").is_none());
            assert_eq!(data["services"][1]["characteristics"][0].get("value"), Some(&json!(null)));
        }
    }

    #[test]
    fn rejects_unknown_types_and_collisions() {
        let build = |code: &str, iid| Accessory::new(7, vec![Service {
            iid: 100, code: "43".into(), properties: vec![Property {
                iid, code: code.into(), ..Default::default()
            }], ..Default::default()
        }]).err();
        assert_eq!(build("FFFF", 108), Some(Error::UnknownType("FFFF".into())));
        assert_eq!(build("25", 100), Some(Error::InvalidId(100)));
    }
}
