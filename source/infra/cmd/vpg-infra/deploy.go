package main

import (
	"context"
	"errors"
	"time"

	"go.vipengele.org/cli/spec"
	"go.vipengele.org/update"
	"k8s.io/client-go/rest"

	"go.vipengele.org/infra/v6/internal/connect"
	"go.vipengele.org/infra/v6/internal/deploy"
	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/namespaces"
	"go.vipengele.org/infra/v6/internal/postgresql"
	"go.vipengele.org/infra/v6/internal/resource"
	"go.vipengele.org/infra/v6/internal/validate"
)

// releaseTimeout is how long a deploy waits to learn the latest release.
const releaseTimeout = 5 * time.Second

// connectFunc reaches the Kubernetes API of a cluster until close is called.
type connectFunc func(context.Context, resource.Cluster) (config *rest.Config, close func(), err error)

// connectSSH is the connectFunc of the production App.
func connectSSH(ctx context.Context, cluster resource.Cluster) (*rest.Config, func(), error) {
	c, err := connect.Open(ctx, cluster)
	if err != nil {
		return nil, nil, err
	}
	return c.Config, c.Close, nil
}

// openCluster returns the cluster that the resource cluster describes.
func openCluster(ctx context.Context, connect connectFunc, cluster resource.Cluster) (*deploy.Cluster, func(), error) {
	config, closeConnection, err := connect(ctx, cluster)
	if err != nil {
		return nil, nil, err
	}
	c, err := deploy.New(config)
	if err != nil {
		closeConnection()
		return nil, nil, err
	}
	return c, closeConnection, nil
}

// loadManifest loads a valid manifest, and prints its warnings.
func loadManifest(inv *spec.Invocation, file string) (validate.Manifest, error) {
	m, warnings, err := validate.Load(file)
	for _, w := range warnings {
		inv.Warning("%s", w)
	}
	return m, err
}

// latestRelease is the tag of the latest release of base, or empty when it cannot
// be learnt.
func latestRelease(ctx context.Context, base update.Config) string {
	resolved, err := base.Resolved()
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	release, err := resolved.Source.Latest(ctx, update.Stable)
	if err != nil {
		return ""
	}
	return release.Tag
}

// newDeploy returns the "deploy" command. base is what the latest release is
// looked up with; it prints its own warning about a newer one.
func newDeploy(base update.Config, connect connectFunc) *spec.Command {
	file := fileFlag()
	return &spec.Command{
		Name:    "deploy",
		Summary: "Make the cluster match the cloud manifest",
		Description: "Connects to the cluster over your SSH access, applies the manifest and removes\n" +
			"what left it. The manifest must be committed to git.",
		Flags:       []spec.Flag{file},
		Annotations: map[string]string{spec.SkipUpdateCheck: ""},
		Run: func(ctx context.Context, inv *spec.Invocation) error {
			entry := file.Get(inv)
			m, err := loadManifest(inv, entry)
			if err != nil {
				return err
			}
			if !m.Cloud {
				return errors.New("deploying an infra manifest is not yet supported: only the cloud manifest can be deployed")
			}
			var files []string
			for _, r := range m.Set.Clusters {
				files = append(files, r.File)
			}
			for _, r := range m.Set.Namespaces {
				files = append(files, r.File)
			}
			for _, r := range m.Set.Postgres {
				files = append(files, r.File)
			}
			for _, r := range m.Set.Vaults {
				files = append(files, r.File)
			}
			committed, err := commitTime(ctx, entry, files)
			if err != nil {
				return err
			}
			client := deploy.Client{
				Version:       base.Version,
				CommitTime:    committed,
				MinVersion:    m.Set.Clusters[0].MinVersion,
				LatestRelease: latestRelease(ctx, base),
			}

			cluster, closeCluster, err := openCluster(ctx, connect, m.Set.Clusters[0])
			if err != nil {
				return err
			}
			defer closeCluster()
			if err := cluster.Check(ctx, m.Set); err != nil {
				return err
			}
			report, err := cluster.Deploy(ctx, client, kube.Input{Set: m.Set, ManifestID: m.ID},
				[]kube.Component{namespaces.Render, postgresql.Render})
			if report.NewerRelease != "" {
				inv.Warning("vpg-infra %s is released, and this is %s", report.NewerRelease, client.Version)
			}
			if printErr := printReport(inv, report); printErr != nil {
				return errors.Join(err, printErr)
			}
			if err != nil {
				return err
			}
			inv.Success("deployed")
			return nil
		},
	}
}

func printReport(inv *spec.Invocation, report deploy.Report) error {
	for _, o := range report.Removed {
		if err := inv.Data("removed %s\n", deploy.Describe(o)); err != nil {
			return err
		}
	}
	for _, k := range report.Kept {
		if err := inv.Data("kept %s: %s is protected\n", deploy.Describe(k.Object), deploy.Describe(k.Protected)); err != nil {
			return err
		}
	}
	return nil
}
