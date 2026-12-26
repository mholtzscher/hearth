use hap::{Error, Result};
use std::{
    fs::{self, DirBuilder, File, OpenOptions},
    io::{ErrorKind, Read, Write},
    os::unix::fs::{DirBuilderExt, MetadataExt, OpenOptionsExt},
    path::Path,
};
use uuid::Uuid;

const LIMIT: u64 = 65536;

pub fn check(ok: bool) -> Result<()> {
    if ok {
        Ok(())
    } else {
        Err(Error::Storage)
    }
}

pub fn directory(dir: &Path, create: bool) -> Result<()> {
    for parent in dir
        .ancestors()
        .skip(1)
        .collect::<Vec<_>>()
        .into_iter()
        .rev()
        .filter(|p| !p.as_os_str().is_empty())
    {
        check(fs::symlink_metadata(parent)?.is_dir())?;
    }
    if create && matches!(fs::symlink_metadata(dir), Err(e) if e.kind()==ErrorKind::NotFound) {
        DirBuilder::new().mode(0o700).create(dir)?;
        File::open(
            dir.parent()
                .filter(|p| !p.as_os_str().is_empty())
                .unwrap_or(Path::new(".")),
        )?
        .sync_all()?;
    }
    let m = fs::symlink_metadata(dir)?;
    check(m.is_dir() && m.mode() & 0o7777 == 0o700)
}

pub fn read(dir: &Path, key: &str) -> Result<Vec<u8>> {
    let file = OpenOptions::new()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
        .open(dir.join(key))?;
    let m = file.metadata()?;
    check(
        m.is_file()
            && m.nlink() == 1
            && matches!(m.mode() & 0o7777, 0o600 | 0o640)
            && m.len() <= LIMIT,
    )?;
    let mut bytes = Vec::new();
    file.take(LIMIT + 1).read_to_end(&mut bytes)?;
    check(bytes.len() as u64 == m.len())?;
    Ok(bytes)
}

pub fn optional(dir: &Path, key: &str) -> Result<Option<Vec<u8>>> {
    match read(dir, key) {
        Err(Error::Io(e)) if e.kind() == ErrorKind::NotFound => Ok(None),
        value => value.map(Some),
    }
}

pub fn write(dir: &Path, key: &str, data: &[u8]) -> Result<()> {
    check(data.len() as u64 <= LIMIT)?;
    optional(dir, key)?;
    let tmp = dir.join(format!(".tmp-{}", Uuid::new_v4()));
    let mut f = OpenOptions::new()
        .create_new(true)
        .write(true)
        .mode(0o600)
        .open(&tmp)?;
    let result = (|| {
        f.write_all(data)?;
        f.sync_all()?;
        fs::rename(&tmp, dir.join(key))?;
        File::open(dir)?.sync_all()?;
        Ok(())
    })();
    if result.is_err() {
        let _ = fs::remove_file(tmp);
    }
    result
}

pub fn remove(dir: &Path, key: &str) -> Result<()> {
    read(dir, key)?;
    fs::remove_file(dir.join(key))?;
    File::open(dir)?.sync_all()?;
    Ok(())
}
