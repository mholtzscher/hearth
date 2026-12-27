pub use hap::characteristic::{Format, Perm, Unit};
use hap::HapType;
use serde::{Deserialize, Serialize};

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(untagged)]
pub enum Scalar {
    Bool(bool),
    UInt(u64),
    Int(i32),
    Float(f64),
    Text(String),
}

#[derive(Debug, PartialEq)]
pub enum Error {
    UnknownType(String),
    InvalidId(u64),
    InvalidLink(u64),
    UnknownCharacteristic(u64, u64),
    WriteOnly,
    InvalidValue,
    InvalidConstraints,
}

pub(crate) fn short_type(code: &str) -> Result<HapType, Error> {
    match code.to_ascii_uppercase().parse() {
        Ok(HapType::Unknown | HapType::Custom(_)) | Err(_) => Err(Error::UnknownType(code.into())),
        Ok(kind) => Ok(kind),
    }
}

#[derive(Default)]
pub struct Property {
    pub iid: u64,
    pub code: String,
    pub format: Format,
    pub perms: Vec<Perm>,
    pub description: Option<String>,
    pub unit: Option<Unit>,
    pub min: Option<Scalar>,
    pub max: Option<Scalar>,
    pub step: Option<Scalar>,
    pub max_len: Option<u16>,
    pub valid: Vec<Scalar>,
    pub value: Option<Scalar>,
}

#[derive(Default)]
pub struct Service {
    pub iid: u64,
    pub code: String,
    pub primary: bool,
    pub hidden: bool,
    pub linked: Vec<u64>,
    pub properties: Vec<Property>,
}
