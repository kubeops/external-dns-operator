/*
Copyright AppsCode Inc. and Contributors.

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

package externaldns

import (
	"context"

	api "kubeops.dev/external-dns-operator/apis/external/v1alpha1"
	"kubeops.dev/external-dns-operator/pkg/credentials"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// Holds the provider Secret until every ExternalDNS referencing it is gone, so
// handleDeletion can still read credentials when Helm/Flux/Argo CD or a namespace
// delete removes the Secret and the ExternalDNS together.
const secretFinalizer = "externaldns.kubeops.dev/secret-in-use"

func referencedSecrets(ctx context.Context, kc client.Client, ns string) (sets.Set[string], error) {
	ednsList := &api.ExternalDNSList{}
	if err := kc.List(ctx, ednsList, client.InNamespace(ns)); err != nil {
		return nil, err
	}
	refs := sets.New[string]()
	for i := range ednsList.Items {
		if name := credentials.SecretRefName(&ednsList.Items[i]); name != "" {
			refs.Insert(name)
		}
	}
	return refs, nil
}

func (r *ExternalDNSReconciler) syncSecretFinalizers(ctx context.Context, ns string) error {
	refs, err := referencedSecrets(ctx, r.Client, ns)
	if err != nil {
		return err
	}

	secrets := &core.SecretList{}
	if err := r.List(ctx, secrets, client.InNamespace(ns)); err != nil {
		return err
	}

	for i := range secrets.Items {
		secret := &secrets.Items[i]
		has := controllerutil.ContainsFinalizer(secret, secretFinalizer)
		want := refs.Has(secret.Name)

		var patch client.Patch
		switch {
		case want && !has && secret.DeletionTimestamp.IsZero():
			patch = client.MergeFromWithOptions(secret.DeepCopy(), client.MergeFromWithOptimisticLock{})
			controllerutil.AddFinalizer(secret, secretFinalizer)
		case !want && has:
			patch = client.MergeFromWithOptions(secret.DeepCopy(), client.MergeFromWithOptimisticLock{})
			controllerutil.RemoveFinalizer(secret, secretFinalizer)
		default:
			continue
		}
		if err := r.Patch(ctx, secret, patch); client.IgnoreNotFound(err) != nil {
			return err
		}
	}
	return nil
}
