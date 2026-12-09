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

using System.Collections.Generic;
using System.Threading.Tasks;
using Agones;
using UnityEngine.Networking;

namespace Tests.TestingEnvironment
{
    public class SpyRequestSender: IRequestSender
    {
        public struct Request
        {
            public string Api;
            public string Json;
            public string Method;
        }

        public string LastApi { get; private set; }
        public string LastJson { get; private set; }
        public string LastMethod { get; private set; }

        /// <summary>
        /// Every request sent, in order.
        /// </summary>
        public List<Request> Requests { get; } = new List<Request>();

        /// <summary>
        /// Whether the next responses are successful.
        /// </summary>
        public bool ResponseOk { get; set; } = true;

        /// <summary>
        /// The JSON body of the next responses.
        /// </summary>
        public string ResponseJson { get; set; } = "{}";

        public Task<AgonesSdk.AsyncResult> SendRequestAsync(string api, string json,
            string method = UnityWebRequest.kHttpVerbPOST)
        {
            LastApi = api;
            LastJson = json;
            LastMethod = method;
            Requests.Add(new Request { Api = api, Json = json, Method = method });
            return Task.FromResult(new AgonesSdk.AsyncResult
            {
                ok = ResponseOk,
                json = ResponseOk ? ResponseJson : null
            });
        }
    }
}
