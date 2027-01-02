package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"filippo.io/age"
	"go.vipengele.org/cli/spec"

	"go.vipengele.org/infra/v6/internal/resource"
)

// newVault returns the "vault" command, which works on the vaults of a cluster.
//
// No error quotes an argument or the standard input, because either may hold a
// private key.
func newVault(connect connectFunc) *spec.Command {
	return &spec.Command{
		Name:    "vault",
		Summary: "Manage the vaults of a cluster",
		Commands: []*spec.Command{{
			Name:     "key",
			Summary:  "Manage the private keys of the vaults",
			Commands: []*spec.Command{newVaultKeySet(connect)},
		}},
	}
}

func newVaultKeySet(connect connectFunc) *spec.Command {
	file := fileFlag()
	return &spec.Command{
		Name:    "set",
		Summary: "Store the private key of a namespace's vault in the cluster",
		Description: "set <namespace>\n\n" +
			"Reads the private key (AGE-SECRET-KEY-...) from the standard input; at a terminal\n" +
			"it asks for it and does not show it. --file is the cloud manifest, which names\n" +
			"the cluster.",
		Args:        spec.ExactArgs(1),
		Flags:       []spec.Flag{file},
		Annotations: map[string]string{spec.SkipUpdateCheck: ""},
		Run: func(ctx context.Context, inv *spec.Invocation) error {
			if err := statEntry(file.Get(inv)); err != nil {
				return err
			}
			m, err := loadManifest(inv, file.Get(inv))
			if err != nil {
				return err
			}
			if !m.Cloud {
				return errors.New("--file is not the cloud manifest, which names the cluster")
			}
			namespace := inv.Args[0]
			if namespace != resource.GlobalNamespace &&
				!slices.ContainsFunc(m.Set.Namespaces, func(n resource.Namespace) bool { return n.Name == namespace }) {
				return errors.New("the cloud manifest declares no such namespace")
			}
			// The host comes from the checkout, so it is shown before the key is read,
			// quoted so that its control characters cannot redraw the line.
			inv.Info("storing the key at %q", m.Set.Clusters[0].Host())
			value, err := readValue(ctx, inv, "Vault key of "+namespace+" (not shown): ")
			if err != nil {
				return err
			}
			// The parse error is dropped: it may quote the key.
			key, err := age.ParseX25519Identity(strings.TrimSpace(string(value))) //nolint:staticcheck // SA1019: vaults use X25519 keys
			if err != nil {
				return errors.New("the standard input does not hold a vault key (AGE-SECRET-KEY-...)")
			}
			if err := checkVaultKey(m.Set.Vaults, namespace, key.Recipient().String()); err != nil {
				return err
			}
			cluster, closeCluster, err := openCluster(ctx, connect, m.Set.Clusters[0])
			if err != nil {
				return err
			}
			defer closeCluster()
			if err := cluster.SetVaultKey(ctx, namespace, key.String()); err != nil {
				return err
			}
			inv.Success("stored the vault key of %s in the cluster", namespace)
			return nil
		},
	}
}

// checkVaultKey refuses a recipient that is not the one of the namespace's vault,
// and, for a namespace with no vault, one that is another vault's.
func checkVaultKey(vaults []resource.Vault, namespace, recipient string) error {
	is := func(v resource.Vault) bool { return strings.TrimSpace(v.Recipient) == recipient }
	if i := slices.IndexFunc(vaults, func(v resource.Vault) bool { return v.Namespace == namespace }); i >= 0 {
		if v := vaults[i]; !is(v) {
			return fmt.Errorf("the key is not the one of the vault's recipient, at %s:%d", v.File, v.LineOf("recipient"))
		}
		return nil
	}
	if i := slices.IndexFunc(vaults, is); i >= 0 {
		return fmt.Errorf("the key is that of the vault at %s:%d", vaults[i].File, vaults[i].LineOf("recipient"))
	}
	return nil
}
