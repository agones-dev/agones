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

#include "agones/sdk.h"

#include <grpcpp/grpcpp.h>

#include <utility>

namespace agones {

struct SDK::SDKImpl {
  std::string host_;
  std::shared_ptr<grpc::Channel> channel_;
  std::unique_ptr<agones::dev::sdk::SDK::Stub> stub_;
  std::unique_ptr<grpc::ClientWriter<agones::dev::sdk::Empty>> health_;
  std::unique_ptr<grpc::ClientContext> health_context_;
};

SDK::SDK() : pimpl_{std::make_unique<SDKImpl>()} {
  const char* port = std::getenv("AGONES_SDK_GRPC_PORT");
  pimpl_->host_ = std::string("localhost:") + (port ? port : "9357");
  pimpl_->channel_ =
      grpc::CreateChannel(pimpl_->host_, grpc::InsecureChannelCredentials());
}

SDK::~SDK() {}

bool SDK::Connect() {
  if (!pimpl_->channel_->WaitForConnected(
          gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                       gpr_time_from_seconds(30, GPR_TIMESPAN)))) {
    std::cerr << "Could not connect to the sidecar at " << pimpl_->host_
              << ".\n";
    return false;
  }

  pimpl_->stub_ = agones::dev::sdk::SDK::NewStub(pimpl_->channel_);

  // Make the health connection.
  agones::dev::sdk::Empty response;
  pimpl_->health_context_ =
      std::unique_ptr<grpc::ClientContext>(new grpc::ClientContext);
  pimpl_->health_ = pimpl_->stub_->Health(&*pimpl_->health_context_, &response);

  return true;
}

grpc::Status SDK::Ready() {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));
  agones::dev::sdk::Empty request;
  agones::dev::sdk::Empty response;

  return pimpl_->stub_->Ready(&context, request, &response);
}

grpc::Status SDK::Allocate() {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));
  agones::dev::sdk::Empty request;
  agones::dev::sdk::Empty response;

  return pimpl_->stub_->Allocate(&context, request, &response);
}

grpc::Status SDK::Reserve(std::chrono::seconds seconds) {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::Duration request;
  request.set_seconds(seconds.count());

  agones::dev::sdk::Empty response;

  return pimpl_->stub_->Reserve(&context, request, &response);
}

bool SDK::Health() {
  agones::dev::sdk::Empty request;
  return pimpl_->health_->Write(request);
}

grpc::Status SDK::GameServer(agones::dev::sdk::GameServer* response) {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));
  agones::dev::sdk::Empty request;

  return pimpl_->stub_->GetGameServer(&context, request, response);
}

grpc::Status SDK::WatchGameServer(
    const std::function<void(const agones::dev::sdk::GameServer&)>& callback) {
  grpc::ClientContext context;
  agones::dev::sdk::Empty request;
  agones::dev::sdk::GameServer gameServer;

  std::unique_ptr<grpc::ClientReader<agones::dev::sdk::GameServer>> reader =
      pimpl_->stub_->WatchGameServer(&context, request);
  while (reader->Read(&gameServer)) {
    callback(gameServer);
  }
  return reader->Finish();
}

grpc::Status SDK::Shutdown() {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));
  agones::dev::sdk::Empty request;
  agones::dev::sdk::Empty response;

  return pimpl_->stub_->Shutdown(&context, request, &response);
}

grpc::Status SDK::SetLabel(std::string key, std::string value) {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::KeyValue request;
  request.set_key(std::move(key));
  request.set_value(std::move(value));

  agones::dev::sdk::Empty response;

  return pimpl_->stub_->SetLabel(&context, request, &response);
}

grpc::Status SDK::SetAnnotation(std::string key, std::string value) {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::KeyValue request;
  request.set_key(std::move(key));
  request.set_value(std::move(value));

  agones::dev::sdk::Empty response;

  return pimpl_->stub_->SetAnnotation(&context, request, &response);
}

grpc::Status SDK::GetCounterCount(std::string key, ::int64_t* count) {
  agones::dev::sdk::Counter counter;
  grpc::Status status = GetCounter(std::move(key), &counter);
  if (status.ok()) {
    *count = counter.count();
  }
  return status;
}

grpc::Status SDK::GetCounter(std::string key, agones::dev::sdk::Counter* counter) {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::GetCounterRequest request;
  request.set_name(std::move(key));
  return pimpl_->stub_->GetCounter(&context, request, counter);
}

grpc::Status SDK::IncrementCounter(std::string key, ::int64_t amount) {
  if (amount < 0) {
    return grpc::Status(grpc::StatusCode::INVALID_ARGUMENT,
                        "amount must be nonnegative");
  }
  if (amount == 0) {
    ::int64_t count;
    return GetCounterCount(std::move(key), &count);
  }

  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::CounterUpdateRequest update;
  update.set_name(std::move(key));
  update.set_countdiff(amount);
  agones::dev::sdk::UpdateCounterRequest request;
  *request.mutable_counterupdaterequest() = std::move(update);
  agones::dev::sdk::Counter response;

  return pimpl_->stub_->UpdateCounter(&context, request, &response);
}

grpc::Status SDK::DecrementCounter(std::string key, ::int64_t amount) {
  if (amount < 0) {
    return grpc::Status(grpc::StatusCode::INVALID_ARGUMENT,
                        "amount must be nonnegative");
  }
  if (amount == 0) {
    ::int64_t count;
    return GetCounterCount(std::move(key), &count);
  }
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::CounterUpdateRequest update;
  update.set_name(std::move(key));
  update.set_countdiff(-amount);
  agones::dev::sdk::UpdateCounterRequest request;
  *request.mutable_counterupdaterequest() = std::move(update);
  agones::dev::sdk::Counter response;

  return pimpl_->stub_->UpdateCounter(&context, request, &response);
}

grpc::Status SDK::SetCounterCount(std::string key, ::int64_t amount) {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::CounterUpdateRequest update;
  update.set_name(std::move(key));
  update.mutable_count()->set_value(amount);
  agones::dev::sdk::UpdateCounterRequest request;
  *request.mutable_counterupdaterequest() = std::move(update);
  agones::dev::sdk::Counter response;

  return pimpl_->stub_->UpdateCounter(&context, request, &response);
}

grpc::Status SDK::GetCounterCapacity(std::string key, ::int64_t* capacity) {
  agones::dev::sdk::Counter counter;
  grpc::Status status = GetCounter(std::move(key), &counter);
  if (status.ok()) {
    *capacity = counter.capacity();
  }
  return status;
}

grpc::Status SDK::SetCounterCapacity(std::string key, ::int64_t amount) {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::CounterUpdateRequest update;
  update.set_name(std::move(key));
  update.mutable_capacity()->set_value(amount);
  agones::dev::sdk::UpdateCounterRequest request;
  *request.mutable_counterupdaterequest() = std::move(update);
  agones::dev::sdk::Counter response;

  return pimpl_->stub_->UpdateCounter(&context, request, &response);
}

grpc::Status SDK::GetListCapacity(std::string key, ::int64_t* capacity) {
  agones::dev::sdk::List list;
  grpc::Status status = GetListValues(std::move(key), &list);
  if (status.ok()) {
    *capacity = list.capacity();
  }
  return status;
}

grpc::Status SDK::GetListValues(std::string key, agones::dev::sdk::List* list) {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::GetListRequest request;
  request.set_name(std::move(key));
  return pimpl_->stub_->GetList(&context, request, list);
}

grpc::Status SDK::SetListCapacity(std::string key, ::int64_t amount) {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::UpdateListRequest request;
  request.mutable_list()->set_name(std::move(key));
  request.mutable_list()->set_capacity(amount);
  request.mutable_update_mask()->add_paths("capacity");
  agones::dev::sdk::List response;

  return pimpl_->stub_->UpdateList(&context, request, &response);
}

grpc::Status SDK::ListContains(std::string key, std::string value, bool* contains) {
  agones::dev::sdk::List list;
  grpc::Status status = GetListValues(std::move(key), &list);
  if (status.ok()) {
    *contains = std::find(list.values().begin(), list.values().end(), value) !=
                list.values().end();
  }
  return status;
}

grpc::Status SDK::GetListLength(std::string key, int* length) {
  agones::dev::sdk::List list;
  grpc::Status status = GetListValues(std::move(key), &list);
  if (status.ok()) {
    *length = list.values_size();
  }
  return status;
}

grpc::Status SDK::AppendListValue(std::string key, std::string value) {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::AddListValueRequest request;
  request.set_name(std::move(key));
  request.set_value(std::move(value));
  agones::dev::sdk::List response;

  return pimpl_->stub_->AddListValue(&context, request, &response);
}

grpc::Status SDK::DeleteListValue(std::string key, std::string value) {
  grpc::ClientContext context;
  context.set_deadline(gpr_time_add(gpr_now(GPR_CLOCK_REALTIME),
                                    gpr_time_from_seconds(30, GPR_TIMESPAN)));

  agones::dev::sdk::RemoveListValueRequest request;
  request.set_name(std::move(key));
  request.set_value(std::move(value));
  agones::dev::sdk::List response;

  return pimpl_->stub_->RemoveListValue(&context, request, &response);
}
}  // namespace agones
