package deploy

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.vipengele.org/infra/v6/internal/kube"
)

var (
	commitTime   = time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	release      = Client{Version: "v7.1.0", CommitTime: commitTime}
	recordPath   = "/apis/coordination.k8s.io/v1/namespaces/vpg-infra/leases/" + kube.VersionRecord(manifestID)
	shortTimings = lockTiming{
		poll: 20 * time.Millisecond, renewEvery: 50 * time.Millisecond, renewWithin: 600 * time.Millisecond, expiry: time.Second,
	}
)

// deployAs deploys a manifest that holds one namespace. While its components run,
// it calls during.
func deployAs(ctx context.Context, cluster *Cluster, client Client, during func(context.Context) error) (Report, error) {
	return cluster.Deploy(ctx, client, kube.Input{ManifestID: manifestID}, []kube.Component{
		func(ctx context.Context, in kube.Input) (kube.Result, error) {
			return rendered(object(namespaceGVK, "", "shop-"+strings.ToLower(manifestID)))[0], during(ctx)
		},
	})
}

func nothing(context.Context) error { return nil }

// record returns the record of the manifest on a fake.
func (f *fakeAPI) record() kube.Object {
	f.Lock()
	defer f.Unlock()
	return f.objects[recordPath].DeepCopy()
}

func lockedFake(t *testing.T) (*fakeAPI, *Cluster) {
	f, cluster := newFake(t)
	cluster.timing = shortTimings
	return f, cluster
}

func TestDeployRecordsWhatItApplies(t *testing.T) {
	f, cluster := lockedFake(t)
	_, err := deployAs(t.Context(), cluster, release, nothing)
	require.NoError(t, err)

	record := f.record()
	assert.Equal(t, map[string]string{annotationVersion: "v7.1.0", annotationCommitTime: "2027-01-02T12:00:00Z"}, record.GetAnnotations())
	assert.Empty(t, holderOf(record))
	assert.NotContains(t, record.GetLabels(), kube.LabelManifest, "a deploy would remove the record")
}

func TestDeployRefusesWhatIsOlderThanTheRecord(t *testing.T) {
	for name, test := range map[string]struct {
		client Client
		want   string // empty when the deploy is not refused
	}{
		"same":                         {release, ""},
		"newer version":                {Client{Version: "v7.10.0", CommitTime: commitTime}, ""},
		"newer commit":                 {Client{Version: "v7.1.0", CommitTime: commitTime.Add(time.Second)}, ""},
		"older version":                {Client{Version: "v7.0.9", CommitTime: commitTime.Add(time.Hour)}, "the version that last deployed this manifest is v7.1.0"},
		"prerelease of the version":    {Client{Version: "v7.1.0-rc.1", CommitTime: commitTime}, "the version that last deployed this manifest is v7.1.0"},
		"build with no version":        {Client{Version: "dev", CommitTime: commitTime}, "has no release version"},
		"older commit":                 {Client{Version: "v8.0.0", CommitTime: commitTime.Add(-time.Second)}, "is older than the one last deployed"},
		"older commit in another zone": {Client{Version: "v8.0.0", CommitTime: commitTime.Add(-time.Second).In(time.FixedZone("", 7200))}, "is older than the one last deployed"},
	} {
		t.Run(name, func(t *testing.T) {
			f, cluster := lockedFake(t)
			_, err := deployAs(t.Context(), cluster, release, nothing)
			require.NoError(t, err)
			f.writes = nil

			_, err = deployAs(t.Context(), cluster, test.client, nothing)
			if test.want == "" {
				assert.NoError(t, err)
				assert.Equal(t, test.client.Version, f.record().GetAnnotations()[annotationVersion])
				return
			}
			assert.ErrorContains(t, err, test.want)
			assert.Empty(t, f.writes)
		})
	}
}

func TestDeployRefusesAClientBelowTheMinimumVersion(t *testing.T) {
	for version, refused := range map[string]bool{"v7.0.9": true, "v7.1.0-rc.1": true, "dev": true, "v7.1.0": false, "v8.0.0": false} {
		t.Run(version, func(t *testing.T) {
			f, cluster := lockedFake(t)
			_, err := deployAs(t.Context(), cluster, Client{Version: version, CommitTime: commitTime, MinVersion: "v7.1.0"}, nothing)
			if refused {
				assert.ErrorContains(t, err, "the min_version of the cluster is v7.1.0")
				assert.Empty(t, f.writes)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestDeployOfABuildWithNoVersionRecordsNone(t *testing.T) {
	f, cluster := lockedFake(t)
	_, err := deployAs(t.Context(), cluster, Client{Version: "dev", CommitTime: commitTime}, nothing)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{annotationCommitTime: "2027-01-02T12:00:00Z"}, f.record().GetAnnotations())

	_, err = deployAs(t.Context(), cluster, release, nothing)
	assert.NoError(t, err)
}

func TestDeployOnlyReportsANewerRelease(t *testing.T) {
	for name, test := range map[string]struct{ version, latest, want string }{
		"newer":                 {"v7.1.0", "v7.2.0", "v7.2.0"},
		"same":                  {"v7.1.0", "v7.1.0", ""},
		"older":                 {"v7.1.0", "v7.0.0", ""},
		"unknown":               {"v7.1.0", "", ""},
		"build with no version": {"dev", "v7.2.0", ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, cluster := lockedFake(t)
			report, err := deployAs(t.Context(), cluster, Client{Version: test.version, CommitTime: commitTime, LatestRelease: test.latest}, nothing)
			require.NoError(t, err)
			assert.Equal(t, test.want, report.NewerRelease)
		})
	}
}

func TestDeployIsRefusedWhileASlowOneRuns(t *testing.T) {
	f, cluster := lockedFake(t)
	_, err := deployAs(t.Context(), cluster, release, func(ctx context.Context) error {
		time.Sleep(shortTimings.expiry + shortTimings.expiry/2)
		second, err := New(f.config)
		require.NoError(t, err)
		second.timing = shortTimings
		_, err = deployAs(ctx, second, release, nothing)
		assert.ErrorIs(t, err, errRunning)
		return nil
	})
	require.NoError(t, err)

	_, err = deployAs(t.Context(), cluster, release, nothing)
	assert.NoError(t, err)
}

func TestDeployTakesTheLockOfADeadDeploy(t *testing.T) {
	f, cluster := lockedFake(t)
	_, err := deployAs(t.Context(), cluster, release, nothing)
	require.NoError(t, err)
	setSpec(f.objects[recordPath], "holderIdentity", "dead")

	start := time.Now()
	_, err = deployAs(t.Context(), cluster, release, nothing)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, time.Since(start), shortTimings.expiry)
}

func TestFailedDeployGivesItsLockUp(t *testing.T) {
	f, cluster := lockedFake(t)
	ctx, cancel := context.WithCancel(t.Context())
	_, err := deployAs(ctx, cluster, Client{Version: "v8.0.0", CommitTime: commitTime}, func(context.Context) error {
		cancel()
		return errors.New("boom")
	})
	require.ErrorContains(t, err, "boom")
	assert.Empty(t, holderOf(f.record()))
	assert.Empty(t, f.record().GetAnnotations(), "a deploy that applied nothing is not recorded")
}

func TestDeployIsRecordedWhenApplyingFails(t *testing.T) {
	f, cluster := lockedFake(t)
	f.fail["PATCH /api/v1/namespaces/shop-"+strings.ToLower(manifestID)] = http.StatusServiceUnavailable
	_, err := deployAs(t.Context(), cluster, release, nothing)
	require.ErrorContains(t, err, "apply Namespace")
	assert.Equal(t, "v7.1.0", f.record().GetAnnotations()[annotationVersion])
}

func TestDeployStopsWhenItLosesItsLock(t *testing.T) {
	for name, lose := range map[string]func(*fakeAPI){
		"it cannot renew":       func(f *fakeAPI) { f.fail["PUT "+recordPath] = http.StatusServiceUnavailable },
		"another deploy has it": func(f *fakeAPI) { setSpec(f.objects[recordPath], "holderIdentity", "other") },
		"the record is gone":    func(f *fakeAPI) { delete(f.objects, recordPath) },
	} {
		t.Run(name, func(t *testing.T) {
			f, cluster := lockedFake(t)
			_, err := deployAs(t.Context(), cluster, release, func(ctx context.Context) error {
				f.Lock()
				lose(f)
				f.Unlock()
				select {
				case <-ctx.Done():
				case <-time.After(shortTimings.expiry):
					t.Error("the deploy still runs when another may take its lock")
				}
				return nil
			})
			assert.ErrorIs(t, err, errLockLost)
			for _, write := range f.writes {
				assert.NotContains(t, write, "PATCH")
			}
		})
	}
}

func TestOnlyOneOfManyDeploysRunsAtATime(t *testing.T) {
	f, _ := lockedFake(t)
	var running, succeeded atomic.Int32
	var group sync.WaitGroup
	for range 8 {
		cluster, err := New(f.config)
		require.NoError(t, err)
		cluster.timing = shortTimings
		group.Go(func() {
			_, err := deployAs(t.Context(), cluster, release, func(context.Context) error {
				assert.EqualValues(t, 1, running.Add(1))
				time.Sleep(4 * shortTimings.renewEvery)
				running.Add(-1)
				return nil
			})
			if err == nil {
				succeeded.Add(1)
			} else {
				assert.ErrorIs(t, err, errRunning)
			}
		})
	}
	group.Wait()
	assert.Positive(t, succeeded.Load())
}
