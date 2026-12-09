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
using System.Collections.Generic;
using System.Threading.Tasks;
using Agones;
using NUnit.Framework;
using Tests.TestingEnvironment;
using UnityEngine;
using UnityEngine.Networking;
using UnityEngine.TestTools;

namespace Tests.Runtime.Agones
{
    /// <summary>
    /// Tests that the stable Counters and Lists methods on AgonesSdk send the expected
    /// requests to the stable SDK server REST endpoints, and parse the responses.
    /// </summary>
    public class AgonesSdkCountersAndListsTests
    {
        private AgonesSdk sut;
        private SpyRequestSender spy;

        [UnitySetUp]
        public IEnumerator UnitySetUp()
        {
            sut = new GameObject().AddComponent<AgonesSdk>();
            // Stop Start() from launching health checks, which would also call the spy.
            sut.healthEnabled = false;
            spy = new SpyRequestSender();
            sut.requestSender = spy;
            yield return null;
        }

        [UnityTearDown]
        public IEnumerator UnityTearDown()
        {
            UnityEngine.Object.Destroy(sut.gameObject);
            yield return null;
        }

        [UnityTest]
        public IEnumerator GetCounterCount_ShouldGetStableCounterEndpoint()
        {
            spy.ResponseJson = "{\"name\":\"rooms\",\"count\":\"4\",\"capacity\":\"10\"}";
            var task = sut.GetCounterCount("rooms");
            yield return AwaitTask(task);
            Assert.AreEqual(4, task.Result);
            AssertLastRequest("/counters/rooms", "{}", UnityWebRequest.kHttpVerbGET);
        }

        [UnityTest]
        public IEnumerator GetCounterCount_ShouldReturnZeroWhenRequestFails()
        {
            spy.ResponseOk = false;
            var task = sut.GetCounterCount("missing");
            yield return AwaitTask(task);
            Assert.AreEqual(0, task.Result);
        }

        [UnityTest]
        public IEnumerator GetCounterCount_ShouldReturnZeroWhenCountIsNotSet()
        {
            // proto3 omits zero values from the JSON response.
            spy.ResponseJson = "{\"name\":\"rooms\",\"capacity\":\"10\"}";
            var task = sut.GetCounterCount("rooms");
            yield return AwaitTask(task);
            Assert.AreEqual(0, task.Result);
        }

        [UnityTest]
        public IEnumerator IncrementCounter_ShouldPatchCountDiff()
        {
            var task = sut.IncrementCounter("rooms", 2);
            yield return AwaitTask(task);
            Assert.IsTrue(task.Result);
            AssertLastRequest("/counters/rooms", "{\"countDiff\":2}", "PATCH");
        }

        [UnityTest]
        public IEnumerator IncrementCounter_ShouldReturnFalseWhenRequestFails()
        {
            spy.ResponseOk = false;
            var task = sut.IncrementCounter("rooms", 2);
            yield return AwaitTask(task);
            Assert.IsFalse(task.Result);
        }

        [UnityTest]
        public IEnumerator IncrementCounter_ShouldThrowOnNegativeAmount()
        {
            var task = sut.IncrementCounter("rooms", -1);
            yield return WaitForTask(task);
            Assert.IsInstanceOf<ArgumentOutOfRangeException>(task.Exception?.InnerException);
            Assert.IsEmpty(spy.Requests);
        }

        [UnityTest]
        public IEnumerator IncrementCounter_ZeroAmountShouldOnlyGetCounter()
        {
            var task = sut.IncrementCounter("rooms", 0);
            yield return AwaitTask(task);
            Assert.IsTrue(task.Result);
            Assert.AreEqual(1, spy.Requests.Count);
            AssertLastRequest("/counters/rooms", "{}", UnityWebRequest.kHttpVerbGET);
        }

        [UnityTest]
        public IEnumerator DecrementCounter_ShouldPatchNegativeCountDiff()
        {
            var task = sut.DecrementCounter("rooms", 3);
            yield return AwaitTask(task);
            Assert.IsTrue(task.Result);
            AssertLastRequest("/counters/rooms", "{\"countDiff\":-3}", "PATCH");
        }

        [UnityTest]
        public IEnumerator DecrementCounter_ShouldThrowOnNegativeAmount()
        {
            var task = sut.DecrementCounter("rooms", -1);
            yield return WaitForTask(task);
            Assert.IsInstanceOf<ArgumentOutOfRangeException>(task.Exception?.InnerException);
            Assert.IsEmpty(spy.Requests);
        }

        [UnityTest]
        public IEnumerator DecrementCounter_ZeroAmountShouldOnlyGetCounter()
        {
            spy.ResponseOk = false;
            var task = sut.DecrementCounter("missing", 0);
            yield return AwaitTask(task);
            Assert.IsFalse(task.Result);
            Assert.AreEqual(1, spy.Requests.Count);
            AssertLastRequest("/counters/missing", "{}", UnityWebRequest.kHttpVerbGET);
        }

        [UnityTest]
        public IEnumerator SetCounterCount_ShouldPatchCount()
        {
            var task = sut.SetCounterCount("rooms", 5);
            yield return AwaitTask(task);
            Assert.IsTrue(task.Result);
            AssertLastRequest("/counters/rooms", "{\"count\":5}", "PATCH");
        }

        [UnityTest]
        public IEnumerator GetCounterCapacity_ShouldGetStableCounterEndpoint()
        {
            spy.ResponseJson = "{\"name\":\"rooms\",\"count\":\"4\",\"capacity\":\"10\"}";
            var task = sut.GetCounterCapacity("rooms");
            yield return AwaitTask(task);
            Assert.AreEqual(10, task.Result);
            AssertLastRequest("/counters/rooms", "{}", UnityWebRequest.kHttpVerbGET);
        }

        [UnityTest]
        public IEnumerator SetCounterCapacity_ShouldPatchCapacity()
        {
            var task = sut.SetCounterCapacity("rooms", 123);
            yield return AwaitTask(task);
            Assert.IsTrue(task.Result);
            AssertLastRequest("/counters/rooms", "{\"capacity\":123}", "PATCH");
        }

        [UnityTest]
        public IEnumerator GetListCapacity_ShouldGetStableListEndpoint()
        {
            spy.ResponseJson = "{\"name\":\"players\",\"capacity\":\"100\",\"values\":[\"test0\"]}";
            var task = sut.GetListCapacity("players");
            yield return AwaitTask(task);
            Assert.AreEqual(100, task.Result);
            AssertLastRequest("/lists/players", "{}", UnityWebRequest.kHttpVerbGET);
        }

        [UnityTest]
        public IEnumerator SetListCapacity_ShouldPatchCapacity()
        {
            var task = sut.SetListCapacity("players", 25);
            yield return AwaitTask(task);
            Assert.IsTrue(task.Result);
            AssertLastRequest("/lists/players", "{\"capacity\":25}", "PATCH");
        }

        [UnityTest]
        public IEnumerator ListContains_ShouldMatchCaseSensitively()
        {
            spy.ResponseJson = "{\"name\":\"players\",\"capacity\":\"100\",\"values\":[\"test0\",\"test1\"]}";
            var found = sut.ListContains("players", "test1");
            yield return AwaitTask(found);
            Assert.IsTrue(found.Result);

            var notFound = sut.ListContains("players", "TEST1");
            yield return AwaitTask(notFound);
            Assert.IsFalse(notFound.Result);
            AssertLastRequest("/lists/players", "{}", UnityWebRequest.kHttpVerbGET);
        }

        [UnityTest]
        public IEnumerator GetListLength_ShouldCountValues()
        {
            spy.ResponseJson = "{\"name\":\"players\",\"capacity\":\"100\",\"values\":[\"test0\",\"test1\",\"test2\"]}";
            var task = sut.GetListLength("players");
            yield return AwaitTask(task);
            Assert.AreEqual(3, task.Result);
            AssertLastRequest("/lists/players", "{}", UnityWebRequest.kHttpVerbGET);
        }

        [UnityTest]
        public IEnumerator GetListLength_ShouldReturnZeroWhenValuesAreNotSet()
        {
            // proto3 omits empty repeated fields from the JSON response.
            spy.ResponseJson = "{\"name\":\"players\",\"capacity\":\"100\"}";
            var task = sut.GetListLength("players");
            yield return AwaitTask(task);
            Assert.AreEqual(0, task.Result);
        }

        [UnityTest]
        public IEnumerator GetListValues_ShouldReturnValues()
        {
            spy.ResponseJson = "{\"name\":\"players\",\"capacity\":\"100\",\"values\":[\"test0\",\"test1\"]}";
            var task = sut.GetListValues("players");
            yield return AwaitTask(task);
            CollectionAssert.AreEqual(new List<string> { "test0", "test1" }, task.Result);
            AssertLastRequest("/lists/players", "{}", UnityWebRequest.kHttpVerbGET);
        }

        [UnityTest]
        public IEnumerator GetListValues_ShouldReturnEmptyListWhenRequestFails()
        {
            spy.ResponseOk = false;
            var task = sut.GetListValues("missing");
            yield return AwaitTask(task);
            Assert.IsNotNull(task.Result);
            Assert.IsEmpty(task.Result);
        }

        [UnityTest]
        public IEnumerator AppendListValue_ShouldPostAddValue()
        {
            var task = sut.AppendListValue("players", "test123");
            yield return AwaitTask(task);
            Assert.IsTrue(task.Result);
            AssertLastRequest("/lists/players:addValue", "{\"value\":\"test123\"}", UnityWebRequest.kHttpVerbPOST);
        }

        [UnityTest]
        public IEnumerator DeleteListValue_ShouldPostRemoveValue()
        {
            var task = sut.DeleteListValue("players", "test123");
            yield return AwaitTask(task);
            Assert.IsTrue(task.Result);
            AssertLastRequest("/lists/players:removeValue", "{\"value\":\"test123\"}", UnityWebRequest.kHttpVerbPOST);
        }

        [UnityTest]
        public IEnumerator DeleteListValue_ShouldReturnFalseWhenRequestFails()
        {
            spy.ResponseOk = false;
            var task = sut.DeleteListValue("players", "missing");
            yield return AwaitTask(task);
            Assert.IsFalse(task.Result);
        }

        [UnityTest]
        public IEnumerator CounterMethods_ShouldEscapeKey()
        {
            var task = sut.SetCounterCount("rooms#1", 5);
            yield return AwaitTask(task);
            AssertLastRequest("/counters/rooms%231", "{\"count\":5}", "PATCH");

            var zero = sut.IncrementCounter("rooms?x", 0);
            yield return AwaitTask(zero);
            AssertLastRequest("/counters/rooms%3Fx", "{}", UnityWebRequest.kHttpVerbGET);

            var get = sut.GetCounterCount("a/b");
            yield return AwaitTask(get);
            AssertLastRequest("/counters/a%2Fb", "{}", UnityWebRequest.kHttpVerbGET);
        }

        [UnityTest]
        public IEnumerator ListMethods_ShouldEscapeKey()
        {
            var append = sut.AppendListValue("players #1", "test123");
            yield return AwaitTask(append);
            AssertLastRequest("/lists/players%20%231:addValue", "{\"value\":\"test123\"}", UnityWebRequest.kHttpVerbPOST);

            var delete = sut.DeleteListValue("players?x", "test123");
            yield return AwaitTask(delete);
            AssertLastRequest("/lists/players%3Fx:removeValue", "{\"value\":\"test123\"}", UnityWebRequest.kHttpVerbPOST);

            var values = sut.GetListValues("players#1");
            yield return AwaitTask(values);
            AssertLastRequest("/lists/players%231", "{}", UnityWebRequest.kHttpVerbGET);
        }

        private void AssertLastRequest(string api, string json, string method)
        {
            Assert.AreEqual(api, spy.LastApi);
            Assert.AreEqual(json, spy.LastJson);
            Assert.AreEqual(method, spy.LastMethod);
        }

        private static IEnumerator WaitForTask(Task task)
        {
            while (!task.IsCompleted)
                yield return null;
        }

        private static IEnumerator AwaitTask(Task task)
        {
            yield return WaitForTask(task);
            if (task.Exception != null)
                throw task.Exception;
        }
    }
}
