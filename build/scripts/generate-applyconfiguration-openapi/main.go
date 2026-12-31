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

// Command generate-applyconfiguration-openapi writes the OpenAPI v2 schema
// consumed by applyconfiguration-gen.

// This script has been copied from the original OpenAPI generation code in Kubernetes and adapted for Agones.
// See this link for more information: https://github.com/kubernetes/kubernetes/blob/7ce54af8fce74a948c59dc8033d830b987e1ca76/staging/src/k8s.io/sample-controller/pkg/generated/openapi/cmd/models-schema/main.go
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"agones.dev/agones/pkg/apis/openapi"

	"k8s.io/kube-openapi/pkg/common"
	openapiutil "k8s.io/kube-openapi/pkg/util"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

const (
	schemaVersion = "2.0"

	title   = "Agones APIs"
	version = "v1"

	fileMode = 0o644
)

// Outputs openAPI schema JSON containing the schema definitions in zz_generated.openapi.go.
func main() {
	err := output()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed: %v", err) // nolint:errcheck
		os.Exit(1)
	}
}

func output() error {
	output := flag.String("output", "", "path to write the OpenAPI v2 schema")
	flag.Parse()

	if *output == "" {
		return fmt.Errorf("--output must be specified")
	}

	refFunc := func(name string) spec.Ref {
		return spec.MustCreateRef(fmt.Sprintf("#/definitions/%s", openapiutil.ToRESTFriendlyName(name)))
	}
	definitions := openapi.GetOpenAPIDefinitions(refFunc)
	schemaDefinitions := make(map[string]spec.Schema, len(definitions))
	for name, definition := range definitions {
		schema := definition.Schema
		if v2Schema, ok := definition.Schema.Extensions[common.ExtensionV2Schema].(spec.Schema); ok {
			schema = v2Schema
		}
		schemaDefinitions[openapiutil.ToRESTFriendlyName(name)] = schema
	}

	schema := spec.Swagger{
		SwaggerProps: spec.SwaggerProps{
			Definitions: schemaDefinitions,
			Info: &spec.Info{
				InfoProps: spec.InfoProps{
					Title:   title,
					Version: version,
				},
			},
			Swagger: schemaVersion,
		},
	}

	data, err := json.Marshal(schema)
	if err != nil {
		return fmt.Errorf("marshal OpenAPI schema: %w", err)
	}

	// Kubernetes original code writes the OpenAPI schema to stdout. But since Agones code runs both `kube::codegen::gen_client` and `${GOBIN}/applyconfiguration-gen` scripts
	//  we need to write the schema to the specified output file instead so that both scripts can access it.
	if err := os.WriteFile(*output, data, fileMode); err != nil {
		return fmt.Errorf("write OpenAPI schema: %w", err)
	}
	return nil
}
