use crate::{
    accessory::Accessory,
    advertise::{Advertiser, Hap},
    callbacks::{self, Answer, Request, Requests, Status},
    controller,
    descriptors::{self, Format, Perm, Scalar, Service},
    discovery::Multicast,
    publication::{self, Publisher, Update},
    store, topology,
};
use hap::server::{IpServer, Server};
use std::{
    collections::{HashMap, HashSet},
    net::SocketAddr,
    path::PathBuf,
    sync::mpsc,
    thread::{self, JoinHandle},
};
use tokio::{net::TcpListener, runtime::Builder, sync::oneshot};

pub struct Options {
    pub directory: PathBuf,
    pub listen: SocketAddr,
    pub name: String,
    pub pin: [u8; 8],
    pub setup_id: String,
    pub interfaces: Vec<String>,
    pub multicast: Multicast,
}

pub struct Descriptor {
    pub aid: u64,
    pub services: Vec<Service>,
}

#[derive(Debug)]
pub enum Error {
    Io(std::io::Error),
    Descriptor(descriptors::Error),
    Hap(hap::Error),
    Discovery(mdns_sd::Error),
    Owner,
}

type Result<T> = std::result::Result<T, Error>;

impl From<hap::Error> for Error {
    fn from(e: hap::Error) -> Self { Self::Hap(e) }
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Identity {
    pub address: SocketAddr,
    pub device_id: [u8; 6],
    pub configuration: u16,
}

struct Ready {
    identity: Identity,
    requests: Requests,
    publisher: Publisher,
}

pub struct Running {
    directory: PathBuf,
    ready: Ready,
    stop: Option<oneshot::Sender<()>>,
    owner: Option<JoinHandle<Result<()>>>,
}

fn join(owner: JoinHandle<Result<()>>) -> Result<()> {
    owner.join().map_err(|_| Error::Owner)?
}

pub fn start(options: Options, descriptors: Vec<Descriptor>) -> Result<Running> {
    let directory = options.directory.clone();
    let (ready, receive) = mpsc::channel();
    let (stop, stopped) = oneshot::channel();
    let owner = thread::Builder::new().name("hap-server".into()).spawn(move || {
        let runtime = Builder::new_current_thread().enable_all().build().map_err(Error::Io)?;
        runtime.block_on(serve(options, descriptors, ready, stopped))
    }).map_err(Error::Io)?;
    match receive.recv() {
        Ok(ready) => Ok(Running { directory, ready, stop: Some(stop), owner: Some(owner) }),
        Err(_) => {
            join(owner)?;
            Err(Error::Owner)
        }
    }
}

impl Running {
    pub fn identity(&self) -> Identity { self.ready.identity }

    pub fn controller_count(&self) -> Result<usize> {
        store::pairing_count(&self.directory).map_err(Error::Hap)
    }

    pub fn active(&self) -> bool {
        self.owner.as_ref().is_some_and(|owner| !owner.is_finished())
    }

    pub fn take(&mut self) -> Option<Request> { self.ready.requests.take() }
    pub fn is_live(&self, id: u64) -> bool { self.ready.requests.is_live(id) }
    pub fn answer(&mut self, id: u64, reply: std::result::Result<Answer, Status>) -> bool {
        self.ready.requests.answer(id, reply)
    }

    pub fn cached(&self, aid: u64, iid: u64) -> std::result::Result<Option<Scalar>, publication::Error> {
        self.ready.publisher.read(aid, iid)
    }

    pub fn publish(&mut self, aid: u64, iid: u64, update: Update)
        -> std::result::Result<bool, publication::Error>
    {
        self.ready.publisher.publish(aid, iid, update)
    }

    pub fn shutdown(mut self) -> Result<()> { self.finish() }

    fn finish(&mut self) -> Result<()> {
        if let Some(stop) = self.stop.take() { let _ = stop.send(()); }
        if let Some(owner) = self.owner.take() { join(owner)?; }
        Ok(())
    }
}

impl Drop for Running {
    fn drop(&mut self) { let _ = self.finish(); }
}

async fn serve(options: Options, descriptors: Vec<Descriptor>, ready: mpsc::Sender<Ready>,
               stopped: oneshot::Receiver<()>) -> Result<()> {
    let mut accessories = Vec::new();
    let mut caches = HashMap::new();
    let mut buttons = HashSet::new();
    let mut aids = Vec::new();
    if descriptors.is_empty() { return Err(Error::Descriptor(descriptors::Error::InvalidId(0))); }
    for Descriptor { aid, services } in descriptors {
        if caches.contains_key(&aid) { return Err(Error::Descriptor(descriptors::Error::InvalidId(aid))); }
        for p in services.iter().flat_map(|s| &s.properties) {
            if p.code == "73" && p.format == Format::UInt8 && p.perms.contains(&Perm::Events) {
                if p.value.is_some() { return Err(Error::Descriptor(descriptors::Error::InvalidValue)); }
                buttons.insert((aid, p.iid));
            }
        }
        let (accessory, cache) = Accessory::new(aid, services).map_err(Error::Descriptor)?;
        accessories.push(accessory);
        caches.insert(aid, cache);
        aids.push(aid);
    }

    let hash = topology::digest(&accessories).map_err(hap::Error::from)?;
    let listener = TcpListener::bind(options.listen).await.map_err(Error::Io)?;
    let address = listener.local_addr().map_err(Error::Io)?;
    let (mut config, mut storage) = store::open(&options.directory, &options.name,
        options.pin, address.ip(), address.port())?;
    storage.prepare_accessories(&mut config, hash, &aids)?;
    let identity = Identity {
        address, device_id: config.device_id.into_array(),
        configuration: config.configuration_number as u16,
    };
    let (storage, mut changes) = controller::observe(storage);
    let server = IpServer::new_without_mdns(config, storage).await?;
    for accessory in accessories { server.add_accessory(accessory).await?; }
    let (hooks, requests) = callbacks::channel();
    let db = server.database_pointer();
    db.lock().await.set_managed(hooks);
    let (publisher, events) = publication::channel(caches, buttons);
    let names: Vec<_> = options.interfaces.iter().map(String::as_str).collect();
    let mut discovery = Advertiser::open(Hap {
        name: options.name, setup_id: options.setup_id, id: identity.device_id,
        configuration: identity.configuration, category: 2, port: address.port(),
        paired: store::pairing_count(&options.directory)? != 0, mfi: false,
    }, &names, options.multicast).map_err(Error::Discovery)?;

    let (cancel, cancelled) = oneshot::channel();
    let serving = server.serve_on(listener, cancelled);
    tokio::pin!(serving);
    ready.send(Ready { identity, requests, publisher }).map_err(|_| Error::Owner)?;
    drop(ready);

    let (finished, outcome) = {
        let refresh = async {
            loop {
                changes.changed().await.map_err(|_| Error::Owner)?;
                let paired = store::pairing_count(&options.directory)? != 0;
                discovery.refresh(paired).map_err(Error::Discovery)?;
            }
        };
        tokio::select! {
            biased;
            result = &mut serving => (true, result.map_err(Error::Hap)),
            _ = stopped => (false, Ok(())),
            result = refresh => (false, result),
            result = publication::run(events, db) => (false, result.map_err(Error::Hap)),
        }
    };
    let result = if finished {
        outcome
    } else {
        let _ = cancel.send(());
        outcome.and(serving.await.map_err(Error::Hap))
    };
    result.and(discovery.close().map_err(Error::Discovery))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::descriptors::Property;
    use std::{fs, net::{TcpListener as Listener, TcpStream}, os::unix::fs::PermissionsExt};
    use uuid::Uuid;

    struct Fixture(PathBuf);
    impl Fixture {
        fn new() -> Self {
            Self(PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(Uuid::new_v4().to_string()))
        }

        fn options(&self) -> Options {
            Options {
                directory: self.0.clone(), listen: "127.0.0.1:0".parse().unwrap(),
                name: "Test Bridge".into(), pin: [0,2,3,4,5,6,7,8], setup_id: "ABC1".into(),
                multicast: Multicast::Disabled, interfaces: vec![],
            }
        }
    }

    impl Drop for Fixture {
        fn drop(&mut self) { let _ = fs::remove_dir_all(&self.0); }
    }

    fn devices() -> Vec<Descriptor> {
        vec![Descriptor { aid: 1, services: vec![
            Service { iid: 1, code: "43".into(), properties: vec![
                Property { iid: 2, code: "25".into(), format: Format::Bool,
                    perms: vec![Perm::PairedRead, Perm::PairedWrite, Perm::Events],
                    value: Some(Scalar::Bool(false)), ..Default::default() }
            ], ..Default::default() },
            Service { iid: 3, code: "89".into(), properties: vec![
                Property { iid: 4, code: "73".into(), format: Format::UInt8,
                    perms: vec![Perm::PairedRead, Perm::Events], ..Default::default() }
            ], ..Default::default() }
        ] }]
    }

    #[test]
    fn restore_queues_equal_state_and_preserves_cache_on_overflow() {
        let (_, cache) = Accessory::new(1, devices().remove(0).services).unwrap();
        let (mut publisher, mut events) = publication::channel(
            HashMap::from([(1, cache)]), HashSet::from([(1, 4)]));
        let original = Some(Scalar::Bool(false));
        assert_eq!(publisher.publish(1, 2, Update::State(original.clone())), Ok(false));
        assert!(events.is_empty());
        assert_eq!(publisher.publish(1, 4, Update::Restore(Some(Scalar::UInt(1)))),
            Err(publication::Error::Invalid(descriptors::Error::InvalidValue)));
        for _ in 0..16 {
            assert_eq!(publisher.publish(1, 2, Update::Restore(original.clone())), Ok(true));
        }
        assert_eq!(events.len(), 16);
        let changed = Some(Scalar::Bool(true));
        for value in [original.clone(), changed.clone()] {
            assert_eq!(publisher.publish(1, 2, Update::Restore(value)), Err(publication::Error::Busy));
        }
        assert_eq!(publisher.read(1, 2), Ok(original));
        events.try_recv().unwrap();
        assert_eq!(publisher.publish(1, 2, Update::Restore(changed.clone())), Ok(true));
        assert_eq!(publisher.read(1, 2), Ok(changed));
    }

    #[test]
    fn ready_publish_join_reopen() {
        let f = Fixture::new();
        let mut running = start(f.options(), devices()).unwrap();
        let first = running.identity();
        assert!(first.address.ip().is_loopback());
        assert_ne!(first.address.port(), 0);
        assert_eq!(first.configuration, 2);
        assert!(running.active());
        assert_eq!(running.controller_count().unwrap(), 0);
        assert!(running.take().is_none());
        let peer = TcpStream::connect(first.address).unwrap();
        let mut options = f.options();
        options.listen = first.address;
        assert!(matches!(start(options, devices()), Err(Error::Io(e)) if e.kind() == std::io::ErrorKind::AddrInUse));
        assert_eq!(running.cached(1, 2), Ok(Some(Scalar::Bool(false))));
        for changed in [true, false] {
            assert_eq!(running.publish(1, 2, Update::State(Some(Scalar::Bool(true)))), Ok(changed));
            assert_eq!(running.publish(1, 4, Update::Button(1)), Ok(true));
        }
        assert_eq!(running.cached(1, 2), Ok(Some(Scalar::Bool(true))));
        assert_eq!(running.cached(1, 4), Ok(None));
        assert!(running.publish(1, 4, Update::Button(3)).is_err());
        let keys = fs::read(f.0.join("keypair")).unwrap();
        assert_eq!(fs::metadata(f.0.join("keypair")).unwrap().permissions().mode() & 0o777, 0o600);
        running.shutdown().unwrap();
        drop(peer);
        for _ in 0..3 {
            let mut options = f.options();
            options.listen = first.address;
            let running = start(options, devices()).unwrap();
            assert_eq!(running.identity(), first);
            assert!(fs::read(f.0.join("keypair")).unwrap() == keys);
            drop(running);
        }
        drop(Listener::bind(first.address).unwrap());
    }

    #[test]
    fn failed_start_releases_bound_socket() {
        let f = Fixture::new();
        let mut options = f.options();
        let addr = Listener::bind(options.listen).unwrap().local_addr().unwrap();
        options.listen = addr;
        options.setup_id.clear();
        assert!(matches!(start(options, devices()), Err(Error::Discovery(_))));
        drop(Listener::bind(addr).unwrap());
    }

    #[tokio::test]
    async fn durable_pairing_edits_signal_refresh() {
        use hap::{pairing::{Pairing, Permissions}, storage::Storage};
        let f = Fixture::new();
        let o = f.options();
        let (_, storage) = store::open(&f.0, &o.name, o.pin, o.listen.ip(), 12345).unwrap();
        let (mut observed, mut changes) = controller::observe(storage);
        let id = Uuid::new_v4();
        assert!(observed.delete_pairing(&id).await.is_err());
        assert!(!changes.has_changed().unwrap());
        observed.save_pairing(&Pairing::new(id, Permissions::Admin, [8; 32])).await.unwrap();
        assert!(changes.has_changed().unwrap());
        changes.borrow_and_update();
        let running = start(f.options(), devices()).unwrap();
        assert_eq!(running.controller_count().unwrap(), 1);
        running.shutdown().unwrap();
        observed.delete_pairing(&id).await.unwrap();
        assert!(changes.has_changed().unwrap());
        assert_eq!(store::pairing_count(&f.0).unwrap(), 0);
    }

    #[tokio::test]
    async fn callback_can_answer_while_publication_waits_for_database() {
        use hap::{futures::poll, storage::Managed};
        let f = Fixture::new();
        let o = f.options();
        let (config, storage) = store::open(&f.0, &o.name, o.pin, o.listen.ip(), 12345).unwrap();
        let server = IpServer::new_without_mdns(config, storage).await.unwrap();
        let (accessory, cache) = Accessory::new(1, devices().remove(0).services).unwrap();
        server.add_accessory(accessory).await.unwrap();
        let db = server.database_pointer();
        let (hooks, mut requests) = callbacks::channel();
        let mut lock = db.lock().await;
        lock.set_managed(hooks.clone());
        let mut write = hooks.write(1, 2, serde_json::Value::Bool(true));
        assert!(poll!(&mut write).is_pending());
        let request = requests.take().unwrap();
        let (mut publisher, events) = publication::channel(
            HashMap::from([(1, cache)]), HashSet::from([(1, 4)]));
        let delivery = publication::run(events, db.clone());
        tokio::pin!(delivery);
        assert_eq!(publisher.publish(1, 4, Update::Button(0)), Ok(true));
        assert!(poll!(&mut delivery).is_pending());
        for _ in 0..16 {
            assert_eq!(publisher.publish(1, 4, Update::Button(0)), Ok(true));
        }
        assert_eq!(publisher.publish(1, 2, Update::State(Some(Scalar::Bool(true)))),
            Err(publication::Error::Busy));
        assert_eq!(publisher.read(1, 2), Ok(Some(Scalar::Bool(false))));
        assert!(requests.answer(request.id, Ok(Answer::Written)));
        assert_eq!(write.await, Ok(()));
        drop(lock);
        drop(publisher);
        tokio::time::timeout(std::time::Duration::from_secs(2), delivery).await.unwrap().unwrap();
    }
}
