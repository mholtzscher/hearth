use hap::storage::Managed;
use std::{sync::Arc, time::Duration};
use tokio::{
    sync::{mpsc, oneshot},
    time::{timeout_at, Instant},
};

#[derive(Debug, PartialEq)]
pub enum Scalar {
    Null,
    Bool(bool),
    Int(i64),
    Float(f64),
    Text(String),
}

#[derive(Debug, PartialEq)]
pub enum Operation {
    Read,
    Write(Scalar),
}

#[derive(Debug, PartialEq)]
pub struct Request {
    pub id: u64,
    pub aid: u64,
    pub iid: u64,
    pub operation: Operation,
}

#[derive(Debug, PartialEq)]
pub enum Answer {
    Value(Scalar),
    Written,
}

#[derive(Clone, Copy, Debug, PartialEq)]
#[repr(i32)]
pub enum Status {
    Communication = -70402,
    Busy = -70403,
    Timeout = -70408,
    Missing = -70409,
    Invalid = -70410,
}

// After admission, failure alone does not establish whether a write ran.
#[derive(Debug, PartialEq)]
enum Failure {
    Before(Status),
    After(Status),
}

impl Failure {
    fn code(self) -> i32 {
        match self {
            Self::Before(status) | Self::After(status) => status as i32,
        }
    }
}

type Reply = Result<Answer, Status>;

struct Pending {
    deadline: Instant,
    reply: oneshot::Sender<Reply>,
}

impl Pending {
    fn expired(&self) -> bool {
        self.reply.is_closed() || Instant::now() >= self.deadline
    }

    fn discard(self) {
        let _ = self.reply.send(Err(Status::Timeout));
    }
}

struct Entry {
    aid: u64,
    iid: u64,
    operation: Operation,
    pending: Pending,
}

pub struct Callbacks {
    tx: mpsc::Sender<Entry>,
    budget: Duration,
}

// Managed runs under the HAP database lock. Answer before reentering HAP.
// One outstanding delivery per worker; dropping Requests releases all waiters.
pub struct Requests {
    rx: mpsc::Receiver<Entry>,
    active: Option<Pending>,
    id: u64,
}

pub fn channel() -> (Arc<Callbacks>, Requests) {
    let (tx, rx) = mpsc::channel(16);
    (
        Arc::new(Callbacks { tx, budget: Duration::from_secs(5) }),
        Requests { rx, active: None, id: 0 },
    )
}

impl Callbacks {
    async fn call(&self, aid: u64, iid: u64, operation: Operation) -> Result<Answer, Failure> {
        let deadline = Instant::now() + self.budget;
        let (reply, response) = oneshot::channel();
        let entry = Entry { aid, iid, operation, pending: Pending { deadline, reply } };
        self.tx.try_send(entry).map_err(|err| Failure::Before(match err {
            mpsc::error::TrySendError::Full(_) => Status::Busy,
            mpsc::error::TrySendError::Closed(_) => Status::Communication,
        }))?;
        timeout_at(deadline, response).await
            .map_err(|_| Failure::After(Status::Timeout))?
            .map_err(|_| Failure::After(Status::Communication))?
            .map_err(Failure::After)
    }
}

impl Requests {
    pub fn take(&mut self) -> Option<Request> {
        if let Some(active) = &self.active {
            if !active.expired() {
                return None;
            }
            self.active.take()?.discard();
        }
        // Bound work even if producers continuously cancel and refill.
        for _ in 0..self.rx.max_capacity() {
            let entry = self.rx.try_recv().ok()?;
            if entry.pending.expired() {
                entry.pending.discard();
                continue;
            }
            self.id += 1;
            self.active = Some(entry.pending);
            return Some(Request {
                id: self.id, aid: entry.aid, iid: entry.iid, operation: entry.operation,
            });
        }
        None
    }

    pub fn is_live(&self, id: u64) -> bool {
        id == self.id && self.active.as_ref().is_some_and(|p| !p.expired())
    }

    pub fn answer(&mut self, id: u64, reply: Reply) -> bool {
        if id != self.id {
            return false;
        }
        let Some(pending) = self.active.take() else { return false };
        if pending.expired() {
            pending.discard();
            return false;
        }
        pending.reply.send(reply).is_ok()
    }

    pub fn shutdown(self) {
        drop(self);
    }
}

#[async_trait::async_trait]
impl Managed for Callbacks {
    async fn read(&self, aid: u64, iid: u64) -> Result<serde_json::Value, i32> {
        use serde_json::Value;
        let answer = self.call(aid, iid, Operation::Read).await.map_err(Failure::code)?;
        let Answer::Value(value) = answer else { return Err(Status::Communication as i32) };
        Ok(match value {
            Scalar::Null => Value::Null,
            Scalar::Bool(v) => Value::Bool(v),
            Scalar::Int(v) => Value::from(v),
            Scalar::Float(v) if v.is_finite() => Value::from(v),
            Scalar::Float(_) => return Err(Status::Invalid as i32),
            Scalar::Text(v) => Value::String(v),
        })
    }

    async fn write(&self, aid: u64, iid: u64, value: serde_json::Value) -> Result<(), i32> {
        use serde_json::Value;
        let scalar = match value {
            Value::Null => Scalar::Null,
            Value::Bool(v) => Scalar::Bool(v),
            Value::Number(n) if n.is_f64() => Scalar::Float(n.as_f64().ok_or(Status::Invalid as i32)?),
            Value::Number(n) => Scalar::Int(n.as_i64().ok_or(Status::Invalid as i32)?),
            Value::String(v) => Scalar::Text(v),
            _ => return Err(Status::Invalid as i32),
        };
        match self.call(aid, iid, Operation::Write(scalar)).await.map_err(Failure::code)? {
            Answer::Written => Ok(()),
            Answer::Value(_) => Err(Status::Communication as i32),
        }
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    use hap::futures::poll;
    use serde_json::json;

    #[tokio::test]
    async fn exact_identity_and_one_reply() {
        let (api, mut worker) = channel();
        let mut write = api.write(u64::MAX, 99, json!("on"));
        assert!(poll!(&mut write).is_pending());
        let request = worker.take().unwrap();
        assert_eq!((request.aid, request.iid), (u64::MAX, 99));
        assert_eq!(request.operation, Operation::Write(Scalar::Text("on".into())));
        assert!(worker.take().is_none());
        assert!(!worker.answer(request.id + 1, Ok(Answer::Written)));
        assert!(worker.is_live(request.id));
        assert!(worker.answer(request.id, Ok(Answer::Written)));
        assert!(!worker.answer(request.id, Ok(Answer::Written)));
        assert_eq!(write.await, Ok(()));

        let mut read = api.read(2, 3);
        assert!(poll!(&mut read).is_pending());
        let next = worker.take().unwrap();
        assert_eq!(next.operation, Operation::Read);
        assert!(!worker.answer(request.id, Err(Status::Busy)));
        assert!(worker.answer(next.id, Ok(Answer::Value(Scalar::Bool(true)))));
        assert_eq!(read.await, Ok(json!(true)));
    }

    #[tokio::test]
    async fn statuses_and_invalid_scalars() {
        let (api, mut worker) = channel();
        for bad in [json!([]), json!({}), json!(u64::MAX)] {
            assert_eq!(api.write(1, 1, bad).await, Err(-70410));
        }
        assert!(worker.take().is_none());
        let mut write = api.write(1, 1, json!(123));
        assert!(poll!(&mut write).is_pending());
        let req = worker.take().unwrap();
        assert_eq!(req.operation, Operation::Write(Scalar::Int(123)));
        assert!(worker.answer(req.id, Err(Status::Invalid)));
        assert_eq!(write.await, Err(-70410));

        for (reply, code) in [
            (Ok(Answer::Value(Scalar::Float(f64::NAN))), -70410),
            (Ok(Answer::Written), -70402),
            (Err(Status::Missing), -70409),
        ] {
            let mut read = api.read(1, 2);
            assert!(poll!(&mut read).is_pending());
            let req = worker.take().unwrap();
            assert!(worker.answer(req.id, reply));
            assert_eq!(read.await, Err(code));
        }
    }

    #[tokio::test]
    async fn overflow_never_delivers_rejected_write() {
        let (api, mut worker) = channel();
        let mut queued = Vec::new();
        for iid in 1..=16 {
            let mut write = api.write(1, iid, json!(true));
            assert!(poll!(&mut write).is_pending());
            queued.push(write);
        }
        assert_eq!(api.write(1, 17, json!(false)).await, Err(-70403));
        for (index, write) in queued.into_iter().enumerate() {
            let req = worker.take().unwrap();
            assert_eq!(req.iid, index as u64 + 1);
            assert!(worker.answer(req.id, Ok(Answer::Written)));
            assert_eq!(write.await, Ok(()));
        }
        assert!(worker.take().is_none());
    }

    #[tokio::test]
    async fn cancelled_and_expired_writes_are_skipped() {
        let (mut api, mut worker) = channel();
        let mut cancelled = api.write(1, 1, json!(true));
        assert!(poll!(&mut cancelled).is_pending());
        drop(cancelled);
        assert!(worker.take().is_none());
        let mut active = api.read(1, 2);
        assert!(poll!(&mut active).is_pending());
        let id = worker.take().unwrap().id;
        drop(active);
        assert!(!worker.is_live(id));
        assert!(!worker.answer(id, Err(Status::Busy)));
        Arc::get_mut(&mut api).unwrap().budget = Duration::ZERO;
        assert_eq!(api.write(1, 3, json!(true)).await, Err(-70408));
        assert!(worker.take().is_none());
    }

    #[tokio::test]
    async fn expired_delivery_rejects_late_answer() {
        let (api, mut worker) = channel();
        let mut write = api.write(3, 9, json!(false));
        assert!(poll!(&mut write).is_pending());
        let id = worker.take().unwrap().id;
        worker.active.as_mut().unwrap().deadline = Instant::now();
        assert!(!worker.is_live(id));
        assert!(!worker.answer(id, Ok(Answer::Written)));
        assert_eq!(write.await, Err(-70408));
        assert!(worker.active.is_none());
    }

    #[tokio::test]
    async fn shutdown_releases_active_and_queued_waiters() {
        let (api, mut worker) = channel();
        let mut read = api.read(1, 1);
        let mut write = api.write(1, 2, json!(null));
        assert!(poll!(&mut read).is_pending());
        assert!(worker.take().is_some());
        assert!(poll!(&mut write).is_pending());
        worker.shutdown();
        assert_eq!(read.await, Err(-70402));
        assert_eq!(write.await, Err(-70402));
        assert_eq!(api.call(1, 3, Operation::Read).await, Err(Failure::Before(Status::Communication)));
    }
}
