use crate::private::{check, optional, read};
use base64::{engine::general_purpose::STANDARD, Engine};
use hap::{
    pairing::{Pairing, Permissions},
    Ed25519Keypair, Error, MacAddress, Result,
};
use serde::{Deserialize, Serialize};
use std::{collections::HashSet, fs, path::Path};
use uuid::Uuid;

#[derive(Serialize, Deserialize)]
#[serde(rename_all = "PascalCase", deny_unknown_fields)]
struct Keys {
    public: String,
    private: String,
}

pub fn encode(keys: &Ed25519Keypair) -> Result<Vec<u8>> {
    Ok(serde_json::to_vec(&Keys {
        public: STANDARD.encode(keys.public.as_bytes()),
        private: STANDARD.encode(keys.to_bytes()),
    })?)
}

fn decode(s: &str) -> Result<Vec<u8>> {
    STANDARD.decode(s).map_err(|_| Error::Storage)
}

pub fn identity(dir: &Path) -> Result<(MacAddress, Ed25519Keypair, u16)> {
    check(read(dir, "schema")? == b"1")?;
    let id = read(dir, "uuid")?;
    let mac: MacAddress = std::str::from_utf8(&id)?.parse()?;
    check(mac.to_string().to_ascii_uppercase().as_bytes() == id)?;
    let keys: Keys = serde_json::from_slice(&read(dir, "keypair")?)?;
    let pair = Ed25519Keypair::from_bytes(&decode(&keys.private)?).map_err(|_| Error::Storage)?;
    check(
        pair.public.as_bytes().as_slice() == decode(&keys.public)?
            && ed25519_dalek::PublicKey::from(&pair.secret) == pair.public,
    )?;
    let version = read(dir, "version")?;
    let n: u16 = std::str::from_utf8(&version)?.parse()?;
    check(n > 0 && n.to_string().as_bytes() == version)?;
    if let Some(hash) = optional(dir, "configHash")? {
        check(hash.len() == 16)?;
    }
    Ok((mac, pair, n))
}

#[derive(Serialize, Deserialize)]
#[serde(rename_all = "PascalCase", deny_unknown_fields)]
struct Controller {
    name: String,
    public_key: String,
    permission: u8,
}

pub fn filename(name: &str) -> String {
    let mut key: String = name.bytes().map(|b| format!("{b:02x}")).collect();
    key.push_str(".pairing");
    key
}

pub fn record(name: String, p: &Pairing) -> Result<Vec<u8>> {
    Ok(serde_json::to_vec(&Controller {
        name,
        public_key: STANDARD.encode(p.public_key),
        permission: p.permissions.as_byte(),
    })?)
}

pub fn controllers(dir: &Path) -> Result<Vec<(String, Pairing)>> {
    let mut result = Vec::new();
    let mut seen = HashSet::new();
    for entry in fs::read_dir(dir)? {
        let file = entry?
            .file_name()
            .into_string()
            .map_err(|_| Error::Storage)?;
        if file.starts_with(".tmp-") {
            continue;
        }
        if file.starts_with("extra-") && !file.ends_with(".pairing") {
            read(dir, &file)?;
            continue;
        }
        if !file.ends_with(".pairing") {
            check(matches!(
                file.as_str(),
                "schema" | "uuid" | "keypair" | "version" | "configHash"
            ))?;
            continue;
        }
        let c: Controller = serde_json::from_slice(&read(dir, &file)?)?;
        let id = Uuid::parse_str(&c.name)
            .ok()
            .filter(|id| id.to_string().eq_ignore_ascii_case(&c.name))
            .ok_or_else(|| {
                std::io::Error::new(
                    std::io::ErrorKind::InvalidData,
                    "unsupported controller identity: expected a hyphenated UUID",
                )
            })?;
        check(filename(&c.name) == file && seen.insert(id))?;
        let key = decode(&c.public_key)?
            .try_into()
            .map_err(|_| Error::Storage)?;
        result.push((
            c.name,
            Pairing::new(id, Permissions::from_byte(c.permission)?, key),
        ));
    }
    Ok(result)
}
