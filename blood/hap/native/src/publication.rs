use crate::{accessory::Cache, descriptors::{Error as Invalid, Scalar}};
use std::collections::{HashMap, HashSet};
use tokio::sync::mpsc;

#[derive(Debug, PartialEq)]
pub enum Error {
    Invalid(Invalid),
    Busy,
    Stopped,
}

pub enum Update {
    State(Option<Scalar>),
    // Reassert canonical state after a failed controller write, even if unchanged.
    Restore(Option<Scalar>),
    Button(u8),
}

pub(crate) struct Event(u64, u64, Option<Scalar>);

pub(crate) struct Publisher {
    caches: HashMap<u64, Cache>,
    buttons: HashSet<(u64, u64)>,
    tx: mpsc::Sender<Event>,
}

pub(crate) fn channel(caches: HashMap<u64, Cache>, buttons: HashSet<(u64, u64)>)
    -> (Publisher, mpsc::Receiver<Event>)
{
    let (tx, rx) = mpsc::channel(16);
    (Publisher { caches, buttons, tx }, rx)
}

impl Publisher {
    pub fn read(&self, aid: u64, iid: u64) -> Result<Option<Scalar>, Error> {
        self.caches.get(&aid).ok_or(Error::Invalid(Invalid::UnknownCharacteristic(aid, iid)))?
            .read(aid, iid).map_err(Error::Invalid)
    }

    // Reserve before mutating the cache: an overflow must remain retryable.
    pub fn publish(&mut self, aid: u64, iid: u64, update: Update) -> Result<bool, Error> {
        if self.tx.is_closed() { return Err(Error::Stopped); }
        let old = self.read(aid, iid)?;
        let button = self.buttons.contains(&(aid, iid));
        let value = match update {
            Update::Button(n) if button && n <= 2 => Some(Scalar::UInt(n.into())),
            Update::State(value) if !button => {
                if old == value { return Ok(false); }
                value
            }
            Update::Restore(value) if !button => value,
            _ => return Err(Error::Invalid(Invalid::InvalidValue)),
        };
        let permit = self.tx.try_reserve().map_err(|e| match e {
            mpsc::error::TrySendError::Full(_) => Error::Busy,
            mpsc::error::TrySendError::Closed(_) => Error::Stopped,
        })?;
        if !button {
            self.caches[&aid].update(aid, iid, value.clone()).map_err(Error::Invalid)?;
        }
        permit.send(Event(aid, iid, value));
        Ok(true)
    }
}

// This future is owned by the server. Never wait for the database on the
// callback worker, which may owe the current database lock holder a reply.
pub(crate) async fn run(mut rx: mpsc::Receiver<Event>, db: hap::pointer::AccessoryDatabase)
    -> hap::Result<()>
{
    while let Some(Event(aid, iid, value)) = rx.recv().await {
        let wire = serde_json::to_value(value)?;
        db.lock().await.notify(aid, iid, wire).await;
    }
    Ok(())
}
