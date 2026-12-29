// Copyright Contributors to Agones a Series of LF Projects, LLC.
// All Rights Reserved.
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

using System;
using System.Collections;
using System.Threading.Tasks;
using Agones;
using NUnit.Framework;
using Tests.TestingEnvironment;
using UnityEngine;
using UnityEngine.Networking;
using UnityEngine.TestTools;

namespace Tests.Runtime.Agones
{
    public class AgonesSdkComplianceTests
    {
        [UnityTest]
        public IEnumerator AgonesSdk_Ready_ShouldInteractWithReadyApiEndpoint()
        {
            var sut = new GameObject().AddComponent<AgonesSdk>();
            var spy = new SpyRequestSender();
            sut.requestSender = spy;
            yield return null;
            var task = sut.Ready();
            yield return AwaitTask(task);
            Assert.IsTrue(spy.LastApi.Contains("/ready"));
            Assert.IsTrue(spy.LastJson.Equals("{}"));
            Assert.AreEqual(spy.LastMethod, UnityWebRequest.kHttpVerbPOST);
        }

        [UnityTest]
        public IEnumerator AgonesSdk_Reserve_ShouldSendTotalSeconds()
        {
            var sut = new GameObject().AddComponent<AgonesSdk>();
            // Stop Start() from launching health checks, which would also call the spy.
            sut.healthEnabled = false;
            var spy = new SpyRequestSender();
            sut.requestSender = spy;
            yield return null;

            var cases = new (TimeSpan duration, int seconds)[]
            {
                (TimeSpan.FromSeconds(30), 30),
                (TimeSpan.FromMinutes(1), 60),
                (TimeSpan.FromSeconds(90), 90),
                (TimeSpan.FromDays(1), 86400),
                // Partial seconds round up, so that they never become 0, which is forever.
                (TimeSpan.FromTicks(1), 1),
                (TimeSpan.FromMilliseconds(500), 1),
                (TimeSpan.FromMilliseconds(1500), 2),
                // Zero is forever, and negative values are treated the same way.
                (TimeSpan.Zero, 0),
                (TimeSpan.FromSeconds(-90), 0),
                (TimeSpan.MinValue, 0),
                // Too large for the request is capped, rather than overflowing.
                (TimeSpan.FromSeconds(int.MaxValue), int.MaxValue),
                (TimeSpan.FromSeconds(int.MaxValue + 1L), int.MaxValue),
                (TimeSpan.MaxValue, int.MaxValue),
            };

            foreach (var (duration, seconds) in cases)
            {
                var task = sut.Reserve(duration);
                yield return AwaitTask(task);
                Assert.IsTrue(task.Result);
                Assert.AreEqual("/reserve", spy.LastApi);
                Assert.AreEqual($"{{\"seconds\":{seconds}}}", spy.LastJson, $"Reserve({duration})");
                Assert.AreEqual(UnityWebRequest.kHttpVerbPOST, spy.LastMethod);
            }
        }

        private IEnumerator AwaitTask(Task task)
        {
            while (!task.IsCompleted)
                yield return null;
            if (task.Exception != null)
                throw task.Exception;
        }
    }
}
