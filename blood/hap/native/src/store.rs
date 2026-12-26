use crate::{
    legacy,
    private::{check, directory, optional, read, remove, write},
};
use hap::{
    accessory::AccessoryCategory, pairing::Pairing, storage::Storage, BonjourFeatureFlag,
    BonjourStatusFlag, Config, Error, Pin, Result,
};
use std::{
    fs,
    net::IpAddr,
    path::{Path, PathBuf},
};
use uuid::Uuid;

pub struct Store {
    dir: PathBuf,
    name: String,
    pin: Pin,
    host: IpAddr,
    port: u16,
    aids: Vec<u64>,
}

pub fn open(
    dir: &Path,
    name: &str,
    pin: [u8; 8],
    host: IpAddr,
    port: u16,
) -> Result<(Config, Store)> {
    let pin = Pin::new(pin)?;
    check(!name.trim().is_empty() && port != 0)?;
    directory(dir, true)?;
    if fs::read_dir(dir)?.next().transpose()?.is_none() {
        let fresh = Config::default();
        let keys = legacy::encode(&fresh.device_ed25519_keypair)?;
        write(
            dir,
            "uuid",
            fresh.device_id.to_string().to_ascii_uppercase().as_bytes(),
        )?;
        write(dir, "keypair", &keys)?;
        write(dir, "version", b"1")?;
        write(dir, "schema", b"1")?;
    }
    let store = Store {
        dir: dir.into(),
        name: name.into(),
        pin,
        host,
        port,
        aids: vec![],
    };
    Ok((store.config()?, store))
}

pub fn pairing_count(dir: &Path) -> Result<usize> {
    directory(dir, false)?;
    legacy::identity(dir)?;
    Ok(legacy::controllers(dir)?.len())
}

impl Store {
    fn config(&self) -> Result<Config> {
        directory(&self.dir, false)?;
        let (device_id, device_ed25519_keypair, version) = legacy::identity(&self.dir)?;
        let paired = !legacy::controllers(&self.dir)?.is_empty();
        Ok(Config {
            name: self.name.clone(),
            pin: self.pin.clone(),
            port: self.port,
            host: self.host,
            device_id,
            device_ed25519_keypair,
            configuration_number: version.into(),
            state_number: 1,
            category: AccessoryCategory::Bridge,
            protocol_version: "1.0".into(),
            status_flag: if paired {
                BonjourStatusFlag::Zero
            } else {
                BonjourStatusFlag::NotPaired
            },
            feature_flag: BonjourFeatureFlag::Zero,
            max_peers: None,
        })
    }

    fn records(&self) -> Result<Vec<(String, Pairing)>> {
        directory(&self.dir, false)?;
        legacy::identity(&self.dir)?;
        legacy::controllers(&self.dir)
    }

    // Seed the server cache before registration so it doesn't increment c# per accessory.
    pub fn prepare_accessories(
        &mut self,
        config: &mut Config,
        hash: [u8; 16],
        aids: &[u64],
    ) -> Result<()> {
        let current = self.config()?;
        check(
            same_identity(&current, config)
                && config.configuration_number == current.configuration_number,
        )?;
        check(
            aids.iter()
                .enumerate()
                .all(|(i, a)| *a != 0 && !aids[..i].contains(a)),
        )?;
        if optional(&self.dir, "configHash")?.as_deref() != Some(hash.as_slice()) {
            let next = current.configuration_number % 65535 + 1;
            write(&self.dir, "version", next.to_string().as_bytes())?;
            write(&self.dir, "configHash", &hash)?;
            config.configuration_number = next;
        }
        self.aids = aids.to_vec();
        Ok(())
    }
}

fn same_identity(a: &Config, b: &Config) -> bool {
    a.device_id == b.device_id
        && a.pin == b.pin
        && a.device_ed25519_keypair.to_bytes() == b.device_ed25519_keypair.to_bytes()
}

fn extra(key: &str) -> Result<String> {
    check(
        !key.is_empty()
            && key.len() <= 128
            && key
                .bytes()
                .all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_'),
    )?;
    check(!matches!(
        key,
        "schema" | "version" | "uuid" | "keypair" | "configHash"
    ))?;
    Ok(format!("extra-{key}"))
}

#[async_trait::async_trait]
impl Storage for Store {
    async fn load_config(&self) -> Result<Config> {
        self.config()
    }
    async fn save_config(&mut self, c: &Config) -> Result<()> {
        let old = self.config()?;
        check(same_identity(&old, c) && (1..=65535).contains(&c.configuration_number))?;
        if old.configuration_number != c.configuration_number {
            write(
                &self.dir,
                "version",
                c.configuration_number.to_string().as_bytes(),
            )?;
        }
        Ok(())
    }
    async fn delete_config(&mut self) -> Result<()> {
        Err(Error::Storage)
    }
    async fn load_aid_cache(&self) -> Result<Vec<u64>> {
        Ok(self.aids.clone())
    }
    async fn save_aid_cache(&mut self, aids: &[u64]) -> Result<()> {
        self.aids = aids.to_vec();
        Ok(())
    }
    async fn delete_aid_cache(&mut self) -> Result<()> {
        self.aids.clear();
        Ok(())
    }
    async fn load_pairing(&self, id: &Uuid) -> Result<Pairing> {
        self.records()?
            .into_iter()
            .find(|(_, p)| p.id == *id)
            .map(|(_, p)| p)
            .ok_or(Error::Storage)
    }
    async fn save_pairing(&mut self, p: &Pairing) -> Result<()> {
        let name = self
            .records()?
            .into_iter()
            .find(|(_, old)| old.id == p.id)
            .map(|(name, _)| name)
            .unwrap_or_else(|| p.id.to_string().to_ascii_uppercase());
        write(
            &self.dir,
            &legacy::filename(&name),
            &legacy::record(name, p)?,
        )
    }
    async fn delete_pairing(&mut self, id: &Uuid) -> Result<()> {
        let (name, _) = self
            .records()?
            .into_iter()
            .find(|(_, p)| p.id == *id)
            .ok_or(Error::Storage)?;
        remove(&self.dir, &legacy::filename(&name))
    }
    async fn list_pairings(&self) -> Result<Vec<Pairing>> {
        Ok(self.records()?.into_iter().map(|(_, p)| p).collect())
    }
    async fn count_pairings(&self) -> Result<usize> {
        pairing_count(&self.dir)
    }
    async fn load_bytes(&self, key: &str) -> Result<Vec<u8>> {
        self.config()?;
        read(&self.dir, &extra(key)?)
    }
    async fn save_bytes(&mut self, key: &str, data: &[u8]) -> Result<()> {
        self.config()?;
        write(&self.dir, &extra(key)?, data)
    }
    async fn delete_bytes(&mut self, key: &str) -> Result<()> {
        self.config()?;
        remove(&self.dir, &extra(key)?)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use base64::{engine::general_purpose::STANDARD, Engine};
    use hap::pairing::Permissions;
    use std::os::unix::fs::{symlink, MetadataExt, PermissionsExt};

    struct Fixture(PathBuf);
    impl Fixture {
        fn new() -> Self {
            Self(Path::new(env!("CARGO_MANIFEST_DIR")).join(Uuid::new_v4().to_string()))
        }
        fn start(&self) -> Result<(Config, Store)> {
            open(
                &self.0,
                "Synthetic",
                [0, 2, 3, 4, 5, 6, 7, 8],
                "127.0.0.1".parse().unwrap(),
                21063,
            )
        }
    }
    impl Drop for Fixture {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }

    #[tokio::test]
    async fn legacy_reopen_and_controller_lifecycle() -> Result<()> {
        let f = Fixture::new();
        directory(&f.0, true)?;
        let keys = Config::default().device_ed25519_keypair;
        let json = serde_json::json!({"Public":STANDARD.encode(keys.public.as_bytes()),"Private":STANDARD.encode(keys.to_bytes())});
        let id = Uuid::new_v4();
        let name = id.to_string();
        let file = legacy::filename(&name);
        let pairing =
            serde_json::json!({"Name":name,"PublicKey":STANDARD.encode([8;32]),"Permission":1});
        for (k, v) in [
            ("uuid", "AA:BB:CC:DD:EE:FF"),
            ("version", "42"),
            ("schema", "1"),
            ("keypair", &json.to_string()),
            ("configHash", "0123456789abcdef"),
            (&file, &pairing.to_string()),
        ] {
            fs::write(f.0.join(k), v)?;
            fs::set_permissions(f.0.join(k), fs::Permissions::from_mode(0o640))?;
        }
        let (mut c, mut s) = f.start()?;
        assert_eq!(c.status_flag, BonjourStatusFlag::Zero);
        assert_eq!(
            c.device_id,
            hap::MacAddress::from([170, 187, 204, 221, 238, 255])
        );
        assert!(c.device_ed25519_keypair.to_bytes() == keys.to_bytes());
        s.prepare_accessories(&mut c, *b"0123456789abcdef", &[1, u64::MAX])?;
        assert_eq!(c.configuration_number, 42);
        assert_eq!(s.load_aid_cache().await?, [1, u64::MAX]);
        assert_eq!(s.load_pairing(&id).await?.permissions, Permissions::Admin);
        let old = fs::metadata(f.0.join(&file))?.ino();
        let replacement = Pairing::new(id, Permissions::User, [7; 32]);
        s.save_pairing(&replacement).await?;
        let m = fs::metadata(f.0.join(&file))?;
        assert_ne!(old, m.ino());
        assert_eq!(m.mode() & 0o777, 0o600);
        let (_, mut s) = f.start()?;
        assert_eq!(s.list_pairings().await?, [replacement.clone()]);
        s.delete_pairing(&id).await?;
        assert_eq!(pairing_count(&f.0)?, 0);
        assert_eq!(
            s.load_config().await?.status_flag,
            BonjourStatusFlag::NotPaired
        );
        s.save_pairing(&replacement).await?;
        assert_eq!(pairing_count(&f.0)?, 1);
        Ok(())
    }

    #[test]
    fn fresh_and_changed_hash() -> Result<()> {
        let f = Fixture::new();
        let (mut c, mut s) = f.start()?;
        assert_eq!(fs::metadata(&f.0)?.mode() & 0o777, 0o700);
        s.prepare_accessories(&mut c, [1; 16], &[1])?;
        assert_eq!(c.configuration_number, 2);
        for entry in fs::read_dir(&f.0)? {
            assert_eq!(entry?.metadata()?.mode() & 0o777, 0o600);
        }
        let (mut again, mut s) = f.start()?;
        assert!(same_identity(&again, &c));
        s.prepare_accessories(&mut again, [2; 16], &[1])?;
        assert_eq!(f.start()?.0.configuration_number, 3);
        Ok(())
    }

    #[tokio::test]
    async fn invalid_inputs_leave_existing_files_untouched() -> Result<()> {
        let f = Fixture::new();
        assert!(open(&f.0, "Test", [0; 8], "127.0.0.1".parse().unwrap(), 1234).is_err());
        assert!(!f.0.exists());
        let (mut c, mut s) = f.start()?;
        assert!(s.save_bytes("schema", b"2").await.is_err());
        assert!(s.save_bytes("../uuid", b"bad").await.is_err());
        c.configuration_number = 65536;
        assert!(s.save_config(&c).await.is_err());
        assert_eq!(read(&f.0, "version")?, b"1");
        for (k, bad) in [
            ("version", "65536"),
            ("schema", "2"),
            ("keypair", "{}"),
            ("uuid", "broken"),
        ] {
            let path = f.0.join(k);
            let original = fs::read(&path)?;
            fs::write(&path, bad)?;
            assert!(f.start().is_err());
            assert!(pairing_count(&f.0).is_err());
            assert!(s
                .save_pairing(&Pairing::new(Uuid::new_v4(), Permissions::User, [0; 32]))
                .await
                .is_err());
            assert_eq!(fs::read(&path)?, bad.as_bytes());
            fs::write(path, original)?;
        }
        fs::write(f.0.join("bad.pairing"), "{}")?;
        assert!(s.count_pairings().await.is_err());
        assert!(f.start().is_err());
        Ok(())
    }

    #[test]
    fn rejects_unsafe_paths_and_incomplete_identity() -> Result<()> {
        let f = Fixture::new();
        f.start()?;
        for (p, mode, restore) in [(&f.0, 0o750, 0o700), (&f.0.join("keypair"), 0o644, 0o600)] {
            fs::set_permissions(p, fs::Permissions::from_mode(mode))?;
            assert!(f.start().is_err());
            fs::set_permissions(p, fs::Permissions::from_mode(restore))?;
        }
        let path = f.0.join("keypair");
        fs::write(&path, vec![1; 65537])?;
        assert!(f.start().is_err());
        fs::remove_file(&path)?;
        assert!(f.start().is_err());
        symlink("schema", &path)?;
        assert!(f.start().is_err());
        assert!(path.is_symlink());
        Ok(())
    }
    const MIXED: &str = "aBCdEf01-2345-4AbC-89de-0f123456789A";
    const ORIGINAL: &str =
        "61424364456630312d323334352d344162432d383964652d306631323334353637383941.pairing";

    // Keep synthetic backups in memory. Compare bytes, modes and inodes without
    // including private contents in assertion diagnostics.
    fn backup(dir: &Path) -> Result<std::collections::BTreeMap<PathBuf, (Vec<u8>, u32, u64)>> {
        let mut files = std::collections::BTreeMap::new();
        for entry in fs::read_dir(dir)? {
            let path = entry?.path();
            let m = fs::metadata(&path)?;
            files.insert(path.clone(), (fs::read(path)?, m.mode(), m.ino()));
        }
        Ok(files)
    }

    fn imported(dir: &Path, file: &str, name: &str) -> Result<()> {
        let record =
            serde_json::json!({"Name":name,"PublicKey":STANDARD.encode([8;32]),"Permission":1});
        fs::write(dir.join(file), serde_json::to_vec(&record)?)?;
        fs::set_permissions(dir.join(file), fs::Permissions::from_mode(0o640))?;
        Ok(())
    }

    #[tokio::test]
    async fn mixed_case_go_name_survives_reopen_and_replace() -> Result<()> {
        let f = Fixture::new();
        let (initial, _) = f.start()?;
        let identity = backup(&f.0)?;
        imported(&f.0, ORIGINAL, MIXED)?;
        let before = backup(&f.0)?;
        let id = Uuid::parse_str(MIXED).unwrap();
        let (_, mut s) = f.start()?;
        assert_eq!(pairing_count(&f.0)?, 1);
        assert_eq!(s.load_pairing(&id).await?.permissions, Permissions::Admin);
        assert!(s.delete_pairing(&Uuid::new_v4()).await.is_err());
        assert!(open(&f.0, "Synthetic", [0; 8], initial.host, initial.port).is_err());
        assert!(backup(&f.0)? == before);

        let replacement = Pairing::new(id, Permissions::User, [7; 32]);
        s.save_pairing(&replacement).await?;
        let (_, mut reopened) = f.start()?;
        assert_eq!(reopened.load_pairing(&id).await?, replacement);
        let record: serde_json::Value = serde_json::from_slice(&fs::read(f.0.join(ORIGINAL))?)?;
        assert_eq!(record["Name"], MIXED);
        assert_eq!(pairing_count(&f.0)?, 1);
        reopened.delete_pairing(&id).await?;
        assert!(same_identity(&initial, &f.start()?.0));
        assert!(backup(&f.0)? == identity);

        // New UUIDs arrive as binary values, with no source spelling.
        reopened.save_pairing(&replacement).await?;
        let upper = MIXED.to_ascii_uppercase();
        let record: serde_json::Value =
            serde_json::from_slice(&fs::read(f.0.join(legacy::filename(&upper)))?)?;
        assert_eq!(record["Name"], upper);
        Ok(())
    }

    #[tokio::test]
    async fn ambiguous_or_unsupported_import_never_mutates_epoch() -> Result<()> {
        let id = Uuid::parse_str(MIXED).unwrap();
        let upper = MIXED.to_ascii_uppercase();
        for name in [
            upper.clone(),
            MIXED.replace("-", ""),
            "legacy-controller".into(),
        ] {
            let f = Fixture::new();
            let (_, mut s) = f.start()?;
            imported(&f.0, ORIGINAL, MIXED)?;
            let bad = legacy::filename(&name);
            imported(&f.0, &bad, &name)?;
            let before = backup(&f.0)?;
            assert!(f.start().is_err());
            assert!(pairing_count(&f.0).is_err());
            assert!(s.load_pairing(&id).await.is_err());
            assert!(s
                .save_pairing(&Pairing::new(id, Permissions::User, [7; 32]))
                .await
                .is_err());
            assert!(s.delete_pairing(&id).await.is_err());
            assert!(backup(&f.0)? == before);
            if name != upper {
                // Rule out rejection merely because the compact spelling aliases MIXED.
                fs::remove_file(f.0.join(ORIGINAL))?;
                let isolated = backup(&f.0)?;
                assert!(
                    matches!(f.start(),Err(Error::Io(e)) if e.kind()==std::io::ErrorKind::InvalidData)
                );
                assert!(backup(&f.0)? == isolated);
            }
        }
        Ok(())
    }
}
