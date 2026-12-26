use crate::descriptors::{short_type, Error, Format, Perm, Property, Scalar};
use hap::characteristic::Characteristic;
use serde::{Deserialize, Serialize, Serializer};
use std::{collections::HashMap, sync::{Arc, RwLock}};

type Cell = Arc<RwLock<Option<Scalar>>>;

// The upstream generic requires Deserialize for controller values. Only the
// descriptor builder can install a live cell; wire input always yields Plain.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(untagged)]
pub(crate) enum Reading {
    #[default]
    Null,
    Plain(Scalar),
    #[serde(skip)]
    Cached(Cell),
}

impl Serialize for Reading {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        match self {
            Self::Null => s.serialize_none(),
            Self::Plain(v) => v.serialize(s),
            Self::Cached(cell) => cell.read().unwrap_or_else(|e| e.into_inner()).serialize(s),
        }
    }
}

fn check(format: Format, value: &Scalar) -> Result<(), Error> {
    use Scalar::*;
    let valid = match (format, value) {
        (Format::Bool, Bool(_)) | (Format::Int32, Int(_)) |
        (Format::UInt64, UInt(_)) | (Format::String | Format::Data | Format::Tlv8, Text(_)) => true,
        (Format::UInt8, UInt(v)) => u8::try_from(*v).is_ok(),
        (Format::UInt16, UInt(v)) => u16::try_from(*v).is_ok(),
        (Format::UInt32, UInt(v)) => u32::try_from(*v).is_ok(),
        (Format::Float, Float(v)) => v.is_finite(),
        _ => false,
    };
    valid.then_some(()).ok_or(Error::InvalidValue)
}

#[derive(Clone, Default)]
pub struct Cache {
    pub(crate) aid: u64,
    entries: HashMap<u64, (Format, Option<Cell>)>,
}

impl Cache {
    fn slot(&self, aid: u64, iid: u64) -> Result<(Format, &Cell), Error> {
        let (format, cell) = self.entries.get(&iid).filter(|_| aid == self.aid)
            .ok_or(Error::UnknownCharacteristic(aid, iid))?;
        Ok((*format, cell.as_ref().ok_or(Error::WriteOnly)?))
    }

    pub fn read(&self, aid: u64, iid: u64) -> Result<Option<Scalar>, Error> {
        let (_, cell) = self.slot(aid, iid)?;
        Ok(cell.read().unwrap_or_else(|e| e.into_inner()).clone())
    }

    /// Cache only. Stateless events use a null reading and separate publication.
    pub fn update(&self, aid: u64, iid: u64, value: Option<Scalar>) -> Result<(), Error> {
        let (format, cell) = self.slot(aid, iid)?;
        if let Some(v) = &value { check(format, v)?; }
        *cell.write().unwrap_or_else(|e| e.into_inner()) = value;
        Ok(())
    }

    pub(crate) fn build(&mut self, p: Property) -> Result<Characteristic<Reading>, Error> {
        let kind = short_type(&p.code)?;
        for v in p.min.iter().chain(&p.max).chain(&p.step).chain(&p.valid) {
            check(p.format, v).map_err(|_| Error::InvalidConstraints)?;
        }
        let cell = if p.perms.contains(&Perm::PairedRead) {
            if let Some(v) = &p.value { check(p.format, v)?; }
            Some(Arc::new(RwLock::new(p.value)))
        } else {
            if p.value.is_some() { return Err(Error::WriteOnly); }
            None
        };
        let reading = cell.clone().map(Reading::Cached).unwrap_or_default();
        self.entries.insert(p.iid, (p.format, cell));
        let valid = (!p.valid.is_empty()).then(|| p.valid.into_iter().map(Reading::Plain).collect());
        Ok(Characteristic::new(
            p.iid, self.aid, kind, p.format, p.perms, p.description, None, reading,
            p.unit, p.max.map(Reading::Plain), p.min.map(Reading::Plain), p.step.map(Reading::Plain),
            p.max_len, None, valid, None, None, None,
        ))
    }
}
