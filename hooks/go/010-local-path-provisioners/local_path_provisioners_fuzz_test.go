/*
Copyright 2026 Flant JSC

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package localpathprovisioners

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/deckhouse/module-sdk/pkg"
	"github.com/deckhouse/module-sdk/pkg/jq"

	"github.com/deckhouse/local-path-provisioner/hooks/go/internal/testsnapshot"
)

type fuzzValuesCollector struct {
	pkg.PatchableValuesCollector
	called bool
	path   string
	value  any
}

func (c *fuzzValuesCollector) Set(path string, value any) {
	c.called = true
	c.path = path
	c.value = value
}

func checkProvisionersHandle(t *testing.T, items []string) {
	t.Helper()

	values := &fuzzValuesCollector{}
	input := &pkg.HookInput{
		Snapshots: testsnapshot.Snapshots{snapshotName: items},
		Values:    values,
	}

	err := handle(context.Background(), input)
	if err != nil {
		return
	}

	if !values.called {
		t.Fatal("handle returned nil error without setting values")
	}
	if values.path != valuesPath {
		t.Fatalf("unexpected values path %q, want %q", values.path, valuesPath)
	}
	provisioners, ok := values.value.([]LocalPathProvisionerInfo)
	if !ok {
		t.Fatalf("unexpected values type %T", values.value)
	}
	if provisioners == nil {
		t.Fatal("values slice must be non-nil so it marshals as [] instead of null")
	}
	if _, err := json.Marshal(provisioners); err != nil {
		t.Fatalf("failed to marshal output values: %v", err)
	}
}

func FuzzHandleLocalPathProvisioners(f *testing.F) {
	// Minimal valid snapshot and CRD object.
	f.Add(
		`{"name":"local1","spec":{"path":"/local","reclaimPolicy":"Retain"}}`,
		`{"apiVersion":"deckhouse.io/v1alpha1","kind":"LocalPathProvisioner","metadata":{"name":"local1"},"spec":{"path":"/local","reclaimPolicy":"Retain"}}`,
	)
	// Realistic production-like CRD with extra fields dropped by JQ filter.
	f.Add(
		`{"name":"localpath-worker","spec":{"nodeGroups":["master","worker"],"path":"/opt/local-path-provisioner","reclaimPolicy":"Delete"}}`,
		`{"apiVersion":"deckhouse.io/v1alpha1","kind":"LocalPathProvisioner","metadata":{"name":"localpath-worker","uid":"8f0c1a2e-5b1d-4c3e-9d7a-2f6b0e4c1a90","labels":{"team":"storage"}},"spec":{"nodeGroups":["master","worker"],"path":"/opt/local-path-provisioner","reclaimPolicy":"Delete","unknown":"dropped"},"status":{"phase":"Ready"}}`,
	)
	// Boundary cases: empty object, null spec, special characters in path.
	f.Add(`{}`, `{}`)
	f.Add(`{"name":"","spec":{"nodeGroups":[],"path":"/opt/pwned\"]}\n---\nkind: Secret","reclaimPolicy":""}}`, `{"metadata":{"name":""},"spec":null}`)
	// Malformed and adversarial inputs.
	f.Add(``, ``)
	f.Add(`{"name":[invalid`, `{"metadata":[invalid`)
	f.Add(`{"name":123,"spec":"not-an-object"}`, `{"metadata":{"name":123},"spec":{"nodeGroups":"not-an-array"}}`)

	query, err := jq.NewQuery(hookConfig.Kubernetes[0].JqFilter)
	if err != nil {
		f.Fatalf("compile jq filter: %v", err)
	}

	f.Fuzz(func(t *testing.T, rawSnapshot, rawObject string) {
		if rawSnapshot == "" {
			checkProvisionersHandle(t, nil)
		}
		checkProvisionersHandle(t, []string{rawSnapshot})

		if rawObject == "" {
			return
		}
		res, err := query.FilterStringObject(context.Background(), rawObject)
		if err != nil {
			return
		}
		checkProvisionersHandle(t, []string{res.String()})
	})
}
