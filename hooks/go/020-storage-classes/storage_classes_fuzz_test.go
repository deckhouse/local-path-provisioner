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

package storageclasses

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/deckhouse/deckhouse/pkg/log"
	"github.com/deckhouse/module-sdk/pkg"
	"github.com/deckhouse/module-sdk/pkg/jq"

	"github.com/deckhouse/local-path-provisioner/hooks/go/internal/testsnapshot"
)

type fuzzPatchCollector struct {
	pkg.PatchCollector
	t       *testing.T
	deleted []string
}

func (p *fuzzPatchCollector) Delete(apiVersion, kind, namespace, name string) {
	if apiVersion != "storage.k8s.io/v1" || kind != "StorageClass" || namespace != "" {
		p.t.Fatalf("unexpected delete target %s %s %s/%s", apiVersion, kind, namespace, name)
	}
	p.deleted = append(p.deleted, name)
}

func FuzzHandleStorageClasses(f *testing.F) {
	// Minimal valid: matching reclaimPolicy, no delete.
	f.Add(
		`{"name":"local1","reclaimPolicy":"Retain"}`,
		`{"name":"local1","reclaimPolicy":"Retain"}`,
	)
	// Realistic drift: reclaimPolicy changed, triggers StorageClass deletion.
	f.Add(
		`{"name":"localpath-worker","reclaimPolicy":"Retain"}`,
		`{"name":"localpath-worker","reclaimPolicy":"Delete"}`,
	)
	// Full Kubernetes objects exercising the JQ filters.
	f.Add(
		`{"apiVersion":"storage.k8s.io/v1","kind":"StorageClass","metadata":{"name":"localpath-worker"},"reclaimPolicy":"Retain"}`,
		`{"apiVersion":"deckhouse.io/v1alpha1","kind":"LocalPathProvisioner","metadata":{"name":"localpath-worker"},"spec":{"reclaimPolicy":"Delete"}}`,
	)
	// Boundary cases: different names, empty objects, empty names.
	f.Add(`{"name":"sc-a","reclaimPolicy":"Retain"}`, `{"name":"sc-b","reclaimPolicy":"Delete"}`)
	f.Add(`{}`, `{}`)
	f.Add(`{"name":"","reclaimPolicy":"Retain"}`, `{"name":"","reclaimPolicy":"Delete"}`)
	// Malformed and adversarial inputs.
	f.Add(``, ``)
	f.Add(`{invalid`, `{"name":"local1","reclaimPolicy":"Delete"}`)
	f.Add(`{"name":42,"reclaimPolicy":true}`, `null`)

	scQuery, err := jq.NewQuery(hookConfig.Kubernetes[0].JqFilter)
	if err != nil {
		f.Fatalf("compile StorageClass jq filter: %v", err)
	}
	crdQuery, err := jq.NewQuery(hookConfig.Kubernetes[1].JqFilter)
	if err != nil {
		f.Fatalf("compile CRD jq filter: %v", err)
	}

	f.Fuzz(func(t *testing.T, scSnapshot, crdSnapshot string) {
		patches := &fuzzPatchCollector{t: t}
		input := &pkg.HookInput{
			Snapshots: testsnapshot.Snapshots{
				storageClassesSnapshot: []string{scSnapshot},
				crdsSnapshot:           []string{crdSnapshot},
			},
			PatchCollector: patches,
			Logger:         log.NewNop(),
		}

		err := handle(context.Background(), input)
		if err == nil {
			var sc, crd StorageClass
			if err := json.Unmarshal([]byte(scSnapshot), &sc); err != nil {
				t.Fatalf("handle succeeded on invalid StorageClass JSON: %v", err)
			}
			if err := json.Unmarshal([]byte(crdSnapshot), &crd); err != nil {
				t.Fatalf("handle succeeded on invalid CRD JSON: %v", err)
			}

			shouldDelete := sc.Name == crd.Name && sc.ReclaimPolicy != crd.ReclaimPolicy
			if shouldDelete {
				if len(patches.deleted) != 1 || patches.deleted[0] != sc.Name {
					t.Fatalf("deleted %v, want [%q]", patches.deleted, sc.Name)
				}
			} else if len(patches.deleted) != 0 {
				t.Fatalf("unexpected delete %v for sc=%+v crd=%+v", patches.deleted, sc, crd)
			}
		}

		// Also exercise the hook's JQ filters on raw objects.
		filteredSC, err := scQuery.FilterStringObject(context.Background(), scSnapshot)
		if err != nil {
			return
		}
		filteredCRD, err := crdQuery.FilterStringObject(context.Background(), crdSnapshot)
		if err != nil {
			return
		}

		jqPatches := &fuzzPatchCollector{t: t}
		jqInput := &pkg.HookInput{
			Snapshots: testsnapshot.Snapshots{
				storageClassesSnapshot: []string{filteredSC.String()},
				crdsSnapshot:           []string{filteredCRD.String()},
			},
			PatchCollector: jqPatches,
			Logger:         log.NewNop(),
		}
		_ = handle(context.Background(), jqInput)
	})
}
