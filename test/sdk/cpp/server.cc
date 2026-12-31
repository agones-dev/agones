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

// A server that starts, and then stops after 60 seconds.
// This example really does nothing other than show how to integrate
// the C++ SDK.

#include <agones/sdk.h>
#include <grpc++/grpc++.h>
#include <iostream>
#include <thread>

// send health check pings
void DoHealth(std::shared_ptr<agones::SDK> sdk) {
  bool ok = sdk->Health();
  std::cout << "Health ping " << (ok ? "sent" : "failed") << "\n" << std::flush;
}

// watch GameServer Updates
void WatchUpdates(std::shared_ptr<agones::SDK> sdk) {
  std::cout << "Starting to watch GameServer updates...\n" << std::flush;
  sdk->WatchGameServer([](const agones::dev::sdk::GameServer& gameserver) {
    std::cout << "GameServer Update:\n"                                 //
              << "\tname: " << gameserver.object_meta().name() << "\n"  //
              << "\tstate: " << gameserver.status().state() << "\n"
              << std::flush;
  });
}

bool TestCounts(const std::shared_ptr<agones::SDK>& sdk) {
  const std::string key = "rooms";
  int64_t counter;
  grpc::Status status = sdk->GetCounterCount(key, &counter);
  if (!status.ok()) {
    std::cerr << "GetCounter failed: " << status.error_message() << "\n";
    return false;
  }
  if (counter != 1) {
    std::cerr << "Counter count should be 1, but is " << counter << "\n";
    return false;
  }

  status = sdk->IncrementCounter(key, 9);
  if (!status.ok()) {
    std::cerr << "Error incrementing Counter: " << status.error_message() << "\n";
    return false;
  }

  status = sdk->DecrementCounter(key, 10);
  if (!status.ok()) {
    std::cerr << "Error decrementing Counter: " << status.error_message() << "\n";
    return false;
  }

  status = sdk->SetCounterCount(key, 10);
  if (!status.ok()) {
    std::cerr << "Error setting Counter count: " << status.error_message() << "\n";
    return false;
  }

  int64_t capacity;
  status = sdk->GetCounterCapacity(key, &capacity);
  if (!status.ok() || capacity != 10) {
    std::cerr << "Error getting Counter capacity: " << status.error_message() << "\n";
    return false;
  }

  status = sdk->SetCounterCapacity(key, 1);
  if (!status.ok()) {
    std::cerr << "Error setting Counter capacity: " << status.error_message() << "\n";
    return false;
  }

  return true;
}

bool TestLists(const std::shared_ptr<agones::SDK>& sdk) {
  // LocalSDKServer starting "players": {Values: []string{"test0", "test1", "test2"}, Capacity: 100}}
  const std::string list = "players";
  const std::vector<std::string> vals = {"test0", "test1", "test2"};

  bool contains;
  grpc::Status status = sdk->ListContains(list, "test1", &contains);
  if (!status.ok() || !contains) {
    std::cerr << "List should contain value \"test1\" err: " << status.error_message() << "\n";
    return false;
  }

  int length;
  status = sdk->GetListLength(list, &length);
  if (!status.ok()) {
    std::cerr << "Error getting List length: " << status.error_message() << "\n";
    return false;
  } else if (length != 3) {
    std::cerr << "List length should be 3, but is " << length << "\n";
    return false;
  }

  agones::dev::sdk::List values;
  status = sdk->GetListValues(list, &values);
  if (!status.ok()) {
    std::cerr << "Error getting List values: " << status.error_message() << "\n";
    return false;
  } else if (vals.size() != values.values_size() ||
             vals[0] != values.values(0) ||
             vals[1] != values.values(1) ||
             vals[2] != values.values(2)) {
    std::cerr << "List values should be {test0, test1, test2}, but is ";
    for (const auto& v : values.values()) 
      std::cerr << v << " ";
      
    std::cerr << "\n";
    return false;
  }

  status = sdk->AppendListValue(list, "test3");
  if (!status.ok()) {
    std::cerr << "Unable to append value \"test3\" err: " << status.error_message() << "\n";
    return false;
  }

  status = sdk->DeleteListValue(list, "test2");
  if (!status.ok()) {
    std::cerr << "Unable to delete value \"test2\" err: " << status.error_message() << "\n";
    return false;
  }

  int64_t capacity;
  status = sdk->GetListCapacity(list, &capacity);
  if (!status.ok()) {
    std::cerr << "Error getting List capacity: " << status.error_message() << "\n";
    return false;
  } else if (capacity != 100) {
    std::cerr << "List capacity should be 100, but is " << capacity << "\n";
    return false;
  }

  status = sdk->SetListCapacity(list, 2);
  if (!status.ok()) {
    std::cerr << "Error setting List capacity: " << status.error_message() << "\n";
    return false;
  }
  
  return true;
}

int main() {
  std::cout << "C++ Game Server has started!\n"
            << "Getting the instance of the SDK.\n" << std::flush;
  auto sdk = std::make_shared<agones::SDK>();

  std::cout << "Attempting to connect...\n" << std::flush;
  if (!sdk->Connect()) {
    std::cerr << "Exiting!\n";
    return -1;
  }
  std::cout << "...handshake complete.\n" << std::flush;

  DoHealth(sdk);
  std::thread watch(WatchUpdates, sdk);

  std::cout << "Marking server as ready...\n" << std::flush;
  grpc::Status status = sdk->Ready();
  if (!status.ok()) {
    std::cerr << "Could not run Ready(): " << status.error_message()
              << ". Exiting!\n";
    return -1;
  }
  std::cout << "...marked Ready\n" << std::flush;

  status = sdk->Allocate();
  if (!status.ok()) {
    std::cerr << "Could not run Allocate(): " << status.error_message()
              << ". Exiting!\n";
    return -1;
  }
  std::cout << "...marked Allocated\n" << std::flush;

  std::chrono::seconds sec(1);
  status = sdk->Reserve(sec);
  if (!status.ok()) {
    std::cerr << "Could not run Reserve(): " << status.error_message()
              << ". Exiting!\n";
    return -1;
  }
  std::cout << "...marked Reserved\n" << std::flush;

  std::cout << "Getting GameServer details...\n" << std::flush;
  agones::dev::sdk::GameServer gameserver;
  status = sdk->GameServer(&gameserver);

  if (!status.ok()) {
    std::cerr << "Could not run GameServer(): " << status.error_message()
              << ". Exiting!\n";
    return -1;
  }

  std::cout << "GameServer name: " << gameserver.object_meta().name() << "\n"
            << std::flush;

  std::cout << "Setting a label\n" << std::flush;
  status = sdk->SetLabel(
      "test-label",
      std::to_string(gameserver.object_meta().creation_timestamp()));
  if (!status.ok()) {
    std::cerr << "Could not run SetLabel(): " << status.error_message()
              << ". Exiting!\n";
    return -1;
  }

  std::cout << "Setting an annotation\n" << std::flush;
  status =
      sdk->SetAnnotation("test-annotation", gameserver.object_meta().uid());
  if (!status.ok()) {
    std::cerr << "Could not run SetAnnotation(): " << status.error_message()
              << ". Exiting!\n";
    return -1;
  }

  if (!TestCounts(sdk)) {
    return -1;
  }

  if (!TestLists(sdk)) {
    return -1;
  }

  for (int i = 0; i < 2; i++) {
    int time = i * 10;
    std::cout << "Running for " + std::to_string(time) + " seconds !\n"
              << std::flush;

    std::this_thread::sleep_for(std::chrono::seconds(10));

    if (i == 1) {
      std::cout << "Shutting down after 10 seconds...\n" << std::flush;
      grpc::Status status = sdk->Shutdown();
      if (!status.ok()) {
        std::cerr << "Could not run Shutdown():" << status.error_message()
                  << ". Exiting!\n";
        return -1;
      }
      std::cout << "...marked for Shutdown\n" << std::flush;
    }
  }
  watch.join();

  return 0;
}
