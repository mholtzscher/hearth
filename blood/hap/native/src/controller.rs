use crate::store::Store;
use hap::{pairing::Pairing, storage::Storage, Config, Result};
use tokio::sync::watch;
use uuid::Uuid;

// The store is the single mutation point for both pair setup and pairing edits.
// Coalesce notifications; the owner rereads the durable count on each wake.
pub(crate) struct Observed {
    inner: Store,
    changed: watch::Sender<()>,
}

pub(crate) fn observe(inner: Store) -> (Observed, watch::Receiver<()>) {
    let (changed, rx) = watch::channel(());
    (Observed { inner, changed }, rx)
}

#[async_trait::async_trait]
impl Storage for Observed {
    async fn save_pairing(&mut self, p: &Pairing) -> Result<()> {
        self.inner.save_pairing(p).await?;
        self.changed.send_replace(());
        Ok(())
    }

    async fn delete_pairing(&mut self, id: &Uuid) -> Result<()> {
        self.inner.delete_pairing(id).await?;
        self.changed.send_replace(());
        Ok(())
    }

    async fn load_config(&self) -> Result<Config> { self.inner.load_config().await }
    async fn save_config(&mut self, c: &Config) -> Result<()> { self.inner.save_config(c).await }
    async fn delete_config(&mut self) -> Result<()> { self.inner.delete_config().await }
    async fn load_aid_cache(&self) -> Result<Vec<u64>> { self.inner.load_aid_cache().await }
    async fn save_aid_cache(&mut self, ids: &[u64]) -> Result<()> { self.inner.save_aid_cache(ids).await }
    async fn delete_aid_cache(&mut self) -> Result<()> { self.inner.delete_aid_cache().await }
    async fn load_pairing(&self, id: &Uuid) -> Result<Pairing> { self.inner.load_pairing(id).await }
    async fn list_pairings(&self) -> Result<Vec<Pairing>> { self.inner.list_pairings().await }
    async fn count_pairings(&self) -> Result<usize> { self.inner.count_pairings().await }
    async fn load_bytes(&self, key: &str) -> Result<Vec<u8>> { self.inner.load_bytes(key).await }
    async fn save_bytes(&mut self, key: &str, bytes: &[u8]) -> Result<()> {
        self.inner.save_bytes(key, bytes).await
    }
    async fn delete_bytes(&mut self, key: &str) -> Result<()> { self.inner.delete_bytes(key).await }
}
