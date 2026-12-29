// Copyright Contributors to Agones a Series of LF Projects, LLC.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

use std::{env, time::Duration};
use tonic::transport::Channel;

mod api {
    tonic::include_proto!("agones.dev.sdk");
}

use api::sdk_client::SdkClient;
pub use api::{
    game_server::{
        status::Port,
        ObjectMeta, Spec, Status,
    },
    GameServer,
};

pub type WatchStream = tonic::Streaming<GameServer>;

use crate::{alpha::Alpha, beta::Beta, errors::Result};

#[inline]
fn empty() -> api::Empty {
    api::Empty {}
}

/// SDK is an instance of the Agones SDK
#[derive(Clone)]
pub struct Sdk {
    client: SdkClient<Channel>,
    alpha: Alpha,
    beta: Beta,
}

impl Sdk {
    /// Starts a new SDK instance, and connects to localhost on the port specified
    /// or else falls back to the `AGONES_SDK_GRPC_PORT` environment variable,
    /// or defaults to 9357.
    ///
    /// # Errors
    ///
    /// - The port specified in `AGONES_SDK_GRPC_PORT` can't be parsed as a `u16`.
    /// - A connection cannot be established with an Agones SDK server
    /// - The handshake takes longer than 30 seconds
    pub async fn new(port: Option<u16>, keep_alive: Option<Duration>) -> Result<Self> {
        let addr: http::Uri = format!(
            "http://localhost:{}",
            port.unwrap_or_else(|| {
                env::var("AGONES_SDK_GRPC_PORT")
                    .ok()
                    .and_then(|s| s.parse().ok())
                    .unwrap_or(9357)
            })
        )
        .parse()?;

        Self::new_internal(addr, keep_alive).await
    }

    pub async fn new_with_host(
        host: Option<String>,
        port: Option<u16>,
        keep_alive: Option<Duration>,
    ) -> Result<Self> {
        let addr: http::Uri = format!(
            "{}:{}",
            host.unwrap_or_else(|| {
                env::var("AGONES_SDK_GRPC_HOST")
                    .ok()
                    .and_then(|s| s.parse().ok())
                    .unwrap_or("http://localhost".to_owned())
            }),
            port.unwrap_or_else(|| {
                env::var("AGONES_SDK_GRPC_PORT")
                    .ok()
                    .and_then(|s| s.parse().ok())
                    .unwrap_or(9357)
            })
        )
        .parse()?;

        Self::new_internal(addr, keep_alive).await
    }

    async fn new_internal(addr: http::Uri, keep_alive: Option<Duration>) -> Result<Self> {
        let builder = tonic::transport::channel::Channel::builder(addr)
            .connect_timeout(Duration::from_secs(30))
            .keep_alive_timeout(keep_alive.unwrap_or_else(|| Duration::from_secs(30)));

        // will only attempt to connect on first invocation, so won't exit straight away.
        let channel = builder.connect_lazy();
        let mut client = SdkClient::new(channel.clone());
        let alpha = Alpha::new(channel.clone());
        let beta = Beta::new(channel);

        tokio::time::timeout(Duration::from_secs(30), async {
            let mut connect_interval = tokio::time::interval(Duration::from_millis(100));

            loop {
                connect_interval.tick().await;
                if client.get_game_server(empty()).await.is_ok() {
                    break;
                }
            }
        })
        .await?;

        Ok(Self { client, alpha, beta })
    }

    /// Alpha returns the Alpha SDK
    #[inline]
    pub fn alpha(&self) -> &Alpha {
        &self.alpha
    }

    /// Beta returns the Beta SDK
    #[inline]
    pub fn beta(&self) -> &Beta {
        &self.beta
    }

    /// Marks the Game Server as ready to receive connections
    pub async fn ready(&mut self) -> Result<()> {
        Ok(self.client.ready(empty()).await.map(|_| ())?)
    }

    /// Allocate the Game Server
    pub async fn allocate(&mut self) -> Result<()> {
        Ok(self.client.allocate(empty()).await.map(|_| ())?)
    }

    /// Marks the Game Server as ready to shutdown
    pub async fn shutdown(&mut self) -> Result<()> {
        Ok(self.client.shutdown(empty()).await.map(|_| ())?)
    }

    /// Returns a [`tokio::sync::mpsc::Sender`] that will emit a health check
    /// every time a message is sent on the channel.
    pub fn health_check(&self) -> tokio::sync::mpsc::Sender<()> {
        let mut health_client = self.clone();
        let (tx, mut rx) = tokio::sync::mpsc::channel(10);

        tokio::task::spawn(async move {
            let health_stream = async_stream::stream! {
                while rx.recv().await.is_some() {
                    yield empty();
                }
            };

            let _ = health_client.client.health(health_stream).await;
        });

        tx
    }

    /// Set a Label value on the backing GameServer record that is stored in Kubernetes
    pub async fn set_label(
        &mut self,
        key: impl Into<String>,
        value: impl Into<String>,
    ) -> Result<()> {
        Ok(self
            .client
            .set_label(api::KeyValue {
                key: key.into(),
                value: value.into(),
            })
            .await
            .map(|_| ())?)
    }

    /// Set a Annotation value on the backing Gameserver record that is stored in Kubernetes
    pub async fn set_annotation(
        &mut self,
        key: impl Into<String>,
        value: impl Into<String>,
    ) -> Result<()> {
        Ok(self
            .client
            .set_annotation(api::KeyValue {
                key: key.into(),
                value: value.into(),
            })
            .await
            .map(|_| ())?)
    }

    /// Returns most of the backing GameServer configuration and Status
    pub async fn get_gameserver(&mut self) -> Result<GameServer> {
        Ok(self
            .client
            .get_game_server(empty())
            .await
            .map(|res| res.into_inner())?)
    }

    /// Reserve marks the Game Server as Reserved for a given duration, at which point
    /// it will return the GameServer to a Ready state.
    /// A duration of zero reserves the Game Server forever.
    /// Do note, the smallest unit available in the duration argument is one second: fractions of a
    /// second are dropped, except that a non-zero duration below one second is sent as one second.
    pub async fn reserve(&mut self, duration: Duration) -> Result<()> {
        Ok(self
            .client
            .reserve(api::Duration {
                seconds: reserve_seconds(duration),
            })
            .await
            .map(|_| ())?)
    }

    /// Watch the backing GameServer configuration on updated
    pub async fn watch_gameserver(&mut self) -> Result<WatchStream> {
        Ok(self
            .client
            .watch_game_server(empty())
            .await
            .map(|stream| stream.into_inner())?)
    }

    /// get_counter_count returns the Count for a Counter, given the Counter's key (name).
    /// Will error if the key was not predefined in the GameServer resource on creation.
    pub async fn get_counter_count(&mut self, key: &str) -> Result<i64> {
        Ok(self
            .client
            .get_counter(api::GetCounterRequest { name: key.to_string() })
            .await
            .map(|c| c.into_inner().count)?)
    }

    /// increment_counter increases a counter by the given nonnegative integer amount.
    /// Will error if the key was not predefined in the GameServer resource on creation, or if the
    /// resulting count would exceed capacity (to the latest knowledge of the SDK); in that case, no
    /// increment occurs. An amount of zero only checks that the Counter exists.
    ///
    /// Note: A potential race condition here is that if count values are set from both the SDK and
    /// through the K8s API (Allocation or otherwise), since the SDK append operation back to the CRD
    /// value is batched asynchronous any value incremented past the capacity will be silently truncated.
    pub async fn increment_counter(&mut self, key: &str, amount: i64) -> Result<()> {
        if amount < 0 {
            return Err(negative_amount(amount));
        }
        self.update_counter_diff(key, amount).await
    }

    /// decrement_counter decreases the current count by the given nonnegative integer amount.
    /// Will error if the key was not predefined in the GameServer resource on creation, or if the
    /// resulting count would be below zero (to the latest knowledge of the SDK); in that case, no
    /// decrement occurs. An amount of zero only checks that the Counter exists.
    pub async fn decrement_counter(&mut self, key: &str, amount: i64) -> Result<()> {
        if amount < 0 {
            return Err(negative_amount(amount));
        }
        self.update_counter_diff(key, -amount).await
    }

    /// set_counter_count sets a count to the given value. Use with care, as this will overwrite any previous
    /// invocations’ value. Cannot be greater than Capacity.
    pub async fn set_counter_count(&mut self, key: &str, amount: i64) -> Result<()> {
        Ok(self
            .client
            .update_counter(api::UpdateCounterRequest {
                counter_update_request: Some(api::CounterUpdateRequest {
                    name: key.to_string(),
                    count: Some(amount),
                    capacity: None,
                    count_diff: 0,
                }),
            })
            .await
            .map(|_| ())?)
    }

    /// get_counter_capacity returns the Capacity for a Counter, given the Counter's key (name).
    /// Will error if the key was not predefined in the GameServer resource on creation.
    pub async fn get_counter_capacity(&mut self, key: &str) -> Result<i64> {
        Ok(self
            .client
            .get_counter(api::GetCounterRequest { name: key.to_string() })
            .await
            .map(|c| c.into_inner().capacity)?)
    }

    /// set_counter_capacity sets the capacity for the given Counter. A capacity of 0 is no capacity.
    pub async fn set_counter_capacity(&mut self, key: &str, amount: i64) -> Result<()> {
        Ok(self
            .client
            .update_counter(api::UpdateCounterRequest {
                counter_update_request: Some(api::CounterUpdateRequest {
                    name: key.to_string(),
                    count: None,
                    capacity: Some(amount),
                    count_diff: 0,
                }),
            })
            .await
            .map(|_| ())?)
    }

    /// get_list_capacity returns the Capacity for a List, given the List's key (name).
    /// Will error if the key was not predefined in the GameServer resource on creation.
    pub async fn get_list_capacity(&mut self, key: &str) -> Result<i64> {
        Ok(self
            .client
            .get_list(api::GetListRequest { name: key.to_string() })
            .await
            .map(|l| l.into_inner().capacity)?)
    }

    /// set_list_capacity sets the capacity for a given list. Capacity must be between 0 and the
    /// server's configured maximum (`gameservers.lists.maxItems` in the Helm values, default 1000).
    /// Will error if the key was not predefined in the GameServer resource on creation.
    pub async fn set_list_capacity(&mut self, key: &str, amount: i64) -> Result<()> {
        Ok(self
            .client
            .update_list(api::UpdateListRequest {
                list: Some(api::List {
                    name: key.to_string(),
                    capacity: amount,
                    values: vec![],
                }),
                update_mask: Some(prost_types::FieldMask {
                    paths: vec!["capacity".to_string()],
                }),
            })
            .await
            .map(|_| ())?)
    }

    /// list_contains returns if a string exists in a List's values list, given the List's key (name)
    /// and the string value. Search is case-sensitive.
    /// Will error if the key was not predefined in the GameServer resource on creation.
    pub async fn list_contains(&mut self, key: &str, value: &str) -> Result<bool> {
        Ok(self
            .client
            .get_list(api::GetListRequest { name: key.to_string() })
            .await
            .map(|l| l.into_inner().values.iter().any(|v| v == value))?)
    }

    /// get_list_length returns the length of the Values list for a List, given the List's key (name).
    /// Will error if the key was not predefined in the GameServer resource on creation.
    pub async fn get_list_length(&mut self, key: &str) -> Result<usize> {
        Ok(self
            .client
            .get_list(api::GetListRequest { name: key.to_string() })
            .await
            .map(|l| l.into_inner().values.len())?)
    }

    /// get_list_values returns the Values for a List, given the List's key (name).
    /// Will error if the key was not predefined in the GameServer resource on creation.
    pub async fn get_list_values(&mut self, key: &str) -> Result<Vec<String>> {
        Ok(self
            .client
            .get_list(api::GetListRequest { name: key.to_string() })
            .await
            .map(|l| l.into_inner().values)?)
    }

    /// append_list_value appends a string to a List's values list, given the List's key (name)
    /// and the string value. Will error if the string already exists in the list.
    /// Will error if the key was not predefined in the GameServer resource on creation.
    /// Will error if the list is already at capacity.
    pub async fn append_list_value(&mut self, key: &str, value: &str) -> Result<()> {
        Ok(self
            .client
            .add_list_value(api::AddListValueRequest {
                name: key.to_string(),
                value: value.to_string(),
            })
            .await
            .map(|_| ())?)
    }

    /// delete_list_value removes a string from a List's values list, given the List's key (name)
    /// and the string value. Will error if the string does not exist in the list.
    /// Will error if the key was not predefined in the GameServer resource on creation.
    pub async fn delete_list_value(&mut self, key: &str, value: &str) -> Result<()> {
        Ok(self
            .client
            .remove_list_value(api::RemoveListValueRequest {
                name: key.to_string(),
                value: value.to_string(),
            })
            .await
            .map(|_| ())?)
    }

    async fn update_counter_diff(&mut self, key: &str, count_diff: i64) -> Result<()> {
        if count_diff == 0 {
            // The SDK server rejects an update with no changes, so only check the Counter exists.
            return Ok(self
                .client
                .get_counter(api::GetCounterRequest { name: key.to_string() })
                .await
                .map(|_| ())?);
        }
        Ok(self
            .client
            .update_counter(api::UpdateCounterRequest {
                counter_update_request: Some(api::CounterUpdateRequest {
                    name: key.to_string(),
                    count: None,
                    capacity: None,
                    count_diff,
                }),
            })
            .await
            .map(|_| ())?)
    }
}

fn reserve_seconds(duration: Duration) -> i64 {
    if duration.is_zero() {
        return 0;
    }
    // The SDK server treats 0 as forever, so don't let a sub-second duration truncate to it.
    std::cmp::max(duration.as_secs() as i64, 1)
}

fn negative_amount(amount: i64) -> crate::errors::Error {
    tonic::Status::invalid_argument(format!("amount must be a positive int64, found {}", amount))
        .into()
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::errors::Error;
    use std::{
        convert::Infallible,
        future::{ready, Ready},
        sync::{Arc, Mutex},
        task::{Context, Poll},
    };
    use tonic::{body::BoxBody, codegen::Service, server::NamedService, Code, Status};

    fn sdk_for(channel: Channel) -> Sdk {
        Sdk {
            client: SdkClient::new(channel.clone()),
            alpha: Alpha::new(channel.clone()),
            beta: Beta::new(channel),
        }
    }

    // An Sdk whose channel points at a closed port, so any call that reaches the network fails
    // with a transport error rather than the client-side validation error.
    fn unconnected_sdk() -> Sdk {
        sdk_for(Channel::from_static("http://127.0.0.1:1").connect_lazy())
    }

    // RecordingServer is an SDK gRPC server that records the path of every RPC it receives.
    // GetCounter fails with NOT_FOUND, as for a Counter that does not exist, and every other RPC
    // fails with INVALID_ARGUMENT, as the SDK server does for an UpdateCounter with no changes.
    #[derive(Clone, Default)]
    struct RecordingServer {
        calls: Arc<Mutex<Vec<String>>>,
    }

    impl NamedService for RecordingServer {
        const NAME: &'static str = "agones.dev.sdk.SDK";
    }

    impl<B> Service<http::Request<B>> for RecordingServer {
        type Response = http::Response<BoxBody>;
        type Error = Infallible;
        type Future = Ready<std::result::Result<Self::Response, Infallible>>;

        fn poll_ready(&mut self, _: &mut Context<'_>) -> Poll<std::result::Result<(), Infallible>> {
            Poll::Ready(Ok(()))
        }

        fn call(&mut self, req: http::Request<B>) -> Self::Future {
            let path = req.uri().path().to_string();
            let status = if path == "/agones.dev.sdk.SDK/GetCounter" {
                Status::not_found("counter not found")
            } else {
                Status::invalid_argument("malformed CounterUpdateRequest")
            };
            self.calls.lock().unwrap().push(path);
            ready(Ok(status.into_http()))
        }
    }

    async fn recording_sdk() -> (Sdk, Arc<Mutex<Vec<String>>>) {
        let server = RecordingServer::default();
        let calls = server.calls.clone();
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();
        tokio::spawn(
            tonic::transport::Server::builder()
                .add_service(server)
                .serve_with_incoming(tokio_stream::wrappers::TcpListenerStream::new(listener)),
        );
        let channel = Channel::from_shared(format!("http://{}", addr))
            .unwrap()
            .connect_lazy();
        (sdk_for(channel), calls)
    }

    fn assert_invalid_argument(result: Result<()>) {
        match result {
            Err(Error::Rpc(status)) => {
                assert_eq!(status.code(), Code::InvalidArgument);
                assert!(status.message().contains("found -1"), "{}", status.message());
            }
            other => panic!("expected InvalidArgument, got {:?}", other),
        }
    }

    #[test]
    fn reserve_seconds_only_sends_zero_for_a_zero_duration() {
        for (duration, expected) in [
            (Duration::ZERO, 0),
            (Duration::from_nanos(1), 1),
            (Duration::from_millis(999), 1),
            (Duration::from_secs(1), 1),
            (Duration::from_millis(2500), 2),
            (Duration::from_secs(12), 12),
        ] {
            assert_eq!(reserve_seconds(duration), expected, "{:?}", duration);
        }
    }

    #[tokio::test]
    async fn increment_counter_rejects_negative_amount() {
        assert_invalid_argument(unconnected_sdk().increment_counter("rooms", -1).await);
    }

    #[tokio::test]
    async fn decrement_counter_rejects_negative_amount() {
        assert_invalid_argument(unconnected_sdk().decrement_counter("rooms", -1).await);
    }

    #[tokio::test]
    async fn zero_counter_diff_only_gets_the_counter() {
        let (mut sdk, calls) = recording_sdk().await;
        for result in [
            sdk.increment_counter("missing", 0).await,
            sdk.decrement_counter("missing", 0).await,
        ] {
            match result {
                Err(Error::Rpc(status)) => assert_eq!(status.code(), Code::NotFound),
                other => panic!("expected NotFound from GetCounter, got {:?}", other),
            }
        }
        assert_eq!(
            *calls.lock().unwrap(),
            vec!["/agones.dev.sdk.SDK/GetCounter"; 2]
        );
    }

    #[tokio::test]
    async fn nonzero_counter_diff_updates_the_counter() {
        let (mut sdk, calls) = recording_sdk().await;
        let _ = sdk.increment_counter("rooms", 1).await;
        let _ = sdk.decrement_counter("rooms", 1).await;
        assert_eq!(
            *calls.lock().unwrap(),
            vec!["/agones.dev.sdk.SDK/UpdateCounter"; 2]
        );
    }
}
