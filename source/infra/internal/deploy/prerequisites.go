package deploy

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"filippo.io/age"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/resource"
)

// prerequisites are what a cluster needs before a deploy, each told by one of its
// resource definitions.
var prerequisites = []struct{ name, definition string }{
	{"cert-manager", "certificates.cert-manager.io"},
	{"trust-manager", "bundles.trust.cert-manager.io"},
	{"Linkerd", "servers.policy.linkerd.io"},
	{"Traefik", "ingressroutes.traefik.io"},
}

// vaultKeyEntry is the entry of the Secret kube.VaultKeyName that holds the key.
const vaultKeyEntry = "key"

var secretKind = schema.GroupVersionKind{Version: "v1", Kind: "Secret"}

// Check changes nothing, and names everything the cluster lacks to deploy set:
// each prerequisite that is not installed, and each vault with entries whose key
// is not stored, or whose stored key is not the one of its recipient. No error
// holds a stored key.
func (c *Cluster) Check(ctx context.Context, set resource.Set) error {
	var missing []error
	for _, p := range prerequisites {
		_, err := c.Get(ctx, definitionKind, "", p.definition)
		switch {
		case apierrors.IsNotFound(err):
			missing = append(missing, fmt.Errorf("the cluster is missing %s (no resource definition %s): install it", p.name, p.definition))
		case err != nil:
			return fmt.Errorf("look for %s: %w", p.name, err)
		}
	}
	for _, v := range set.Vaults {
		if len(v.Secrets) == 0 {
			continue
		}
		// The error of a Get holds no part of the Secret.
		secret, err := c.Get(ctx, secretKind, v.Namespace, kube.VaultKeyName)
		switch {
		case apierrors.IsNotFound(err):
			missing = append(missing, fmt.Errorf("the cluster has no vault key for the namespace %s: store it with `vpg-infra vault key set %s`", v.Namespace, v.Namespace))
		case err != nil:
			return fmt.Errorf("look for the vault key of the namespace %s: %w", v.Namespace, err)
		case !isKeyOf(secret, v.Recipient):
			missing = append(missing, fmt.Errorf("the key stored for the namespace %s is not the one of the vault's recipient: store it with `vpg-infra vault key set %s`", v.Namespace, v.Namespace))
		}
	}
	return errors.Join(missing...)
}

// isKeyOf reports whether secret holds the private key of recipient.
func isKeyOf(secret kube.Object, recipient string) bool {
	// An absent entry reads as empty, which is no key. The decode and parse errors
	// are dropped: they may quote the key.
	encoded, _, _ := unstructured.NestedString(secret.Object, "data", vaultKeyEntry)
	value, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}
	key, err := age.ParseX25519Identity(strings.TrimSpace(string(value))) //nolint:staticcheck // SA1019: vaults use X25519 keys
	return err == nil && key.Recipient().String() == strings.TrimSpace(recipient)
}

// SetVaultKey stores the private key of the vault of namespace, creating the
// namespace when it is absent: the first deploy needs the key of global before it
// creates that namespace. Neither object carries kube.LabelManifest, so no deploy
// removes the key. key is in no error.
func (c *Cluster) SetVaultKey(ctx context.Context, namespace, key string) error {
	if err := c.createNamespace(ctx, namespace); err != nil {
		return err
	}
	secrets, err := c.resource(secretKind, namespace)
	if err != nil {
		return fmt.Errorf("store the vault key: %w", err)
	}
	o := &unstructured.Unstructured{Object: map[string]any{
		"type":       "Opaque",
		"stringData": map[string]any{vaultKeyEntry: key},
	}}
	o.SetGroupVersionKind(secretKind)
	o.SetNamespace(namespace)
	o.SetName(kube.VaultKeyName)
	if _, err := secrets.Apply(ctx, kube.VaultKeyName, o, metav1.ApplyOptions{FieldManager: fieldManager, Force: true}); err != nil {
		return fmt.Errorf("store the vault key: %w", err)
	}
	return nil
}
