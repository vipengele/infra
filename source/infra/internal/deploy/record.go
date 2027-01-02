package deploy

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"golang.org/x/mod/semver"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/util/retry"

	"go.vipengele.org/infra/v6/internal/kube"
)

// The annotations of a manifest's record: the version of vpg-infra that last
// applied the manifest, absent for a build without a release version, and the
// time of the commit it applied.
const (
	annotationVersion    = "vpg-infra.vipengele.org/version"
	annotationCommitTime = "vpg-infra.vipengele.org/commit-time"
)

// recordKind is the kind of a manifest's record. One object holds the record and
// the lock, so that the API server refuses to lock a record that changed after it
// was checked. It does not carry kube.LabelManifest: a deploy must not remove it.
var recordKind = schema.GroupVersionKind{Group: "coordination.k8s.io", Version: "v1", Kind: "Lease"}

var (
	errRunning  = errors.New("another deploy of this manifest is running: deploy again once it has ended")
	errLockLost = errors.New("the deploy stopped because it lost its lock on the manifest: deploy again")
)

// lockTiming is how a running deploy shows that it is alive. renewWithin is
// shorter than expiry, so a deploy that cannot renew its lock has stopped before
// another takes it. Versions of vpg-infra share locks, so expiry must exceed the
// renewWithin of every other version.
type lockTiming struct {
	poll        time.Duration // between two looks at the lock of another deploy
	renewEvery  time.Duration
	renewWithin time.Duration // a deploy whose last renewal is older stops
	expiry      time.Duration // a lock that did not change for this long is of a dead deploy
}

var defaultLockTiming = lockTiming{
	poll:        2 * time.Second,
	renewEvery:  10 * time.Second,
	renewWithin: 40 * time.Second,
	expiry:      time.Minute,
}

// Client is the vpg-infra that deploys, and the commit it deploys.
type Client struct {
	// Version is the version selfupdate.Version returns. A build without a release
	// version is refused wherever there is a version to compare it with.
	Version string
	// CommitTime is the committer time of the commit the manifest is read from.
	CommitTime time.Time
	// MinVersion is the min_version of the cluster, or empty.
	MinVersion string
	// LatestRelease is the tag of the latest release, or empty when it is unknown.
	LatestRelease string
}

// atLeast refuses a client that is older than version, which what describes. An
// empty version refuses nothing.
func (c Client) atLeast(version, what string) error {
	switch {
	case version == "":
		return nil
	case !semver.IsValid(c.Version):
		return fmt.Errorf("%s is %s, and this build of vpg-infra (%s) has no release version: deploy with a release", what, version, c.Version)
	case semver.Compare(c.Version, version) < 0:
		return fmt.Errorf("%s is %s, and this is vpg-infra %s: update vpg-infra", what, version, c.Version)
	}
	return nil
}

// newerRelease returns the latest release when it is newer than the client.
func (c Client) newerRelease() string {
	if semver.IsValid(c.Version) && semver.Compare(c.LatestRelease, c.Version) > 0 {
		return c.LatestRelease
	}
	return ""
}

// checkRecord refuses a client or a commit that is older than what record holds.
func (c Client) checkRecord(record kube.Object) error {
	annotations := record.GetAnnotations()
	if err := c.atLeast(annotations[annotationVersion], "the version that last deployed this manifest"); err != nil {
		return err
	}
	recorded, ok := annotations[annotationCommitTime]
	if !ok {
		return nil
	}
	last, err := time.Parse(time.RFC3339, recorded)
	if err != nil {
		return fmt.Errorf("read the commit time in the record of the manifest: %w", err)
	}
	if c.CommitTime.Before(last) {
		return fmt.Errorf("the commit of %s is older than the one last deployed, of %s, as the Lease %s/%s records: deploy a newer commit",
			c.CommitTime.UTC().Format(time.RFC3339), recorded, kube.Namespace, record.GetName())
	}
	return nil
}

// lock is the right of one deploy to change what its manifest holds.
type lock struct {
	records dynamic.ResourceInterface
	name    string
	holder  string // another one for each deploy
	timing  lockTiming
	renewed time.Time // before the request that last wrote the lock
}

// lock waits for a lock whose deploy has died, and refuses while that deploy is
// alive. It compares no clock with that of another machine: a deploy is alive when
// its lock changes while lock looks at it.
func (c *Cluster) lock(ctx context.Context, manifestID string, client Client) (*lock, error) {
	records, err := c.resource(recordKind, kube.Namespace)
	if err != nil {
		return nil, err
	}
	l := &lock{records: records, name: kube.VersionRecord(manifestID), holder: rand.Text(), timing: c.timing}
	var seen string // the version of the record when it was first seen locked
	var since time.Time
	for {
		record, err := records.Get(ctx, l.name, metav1.GetOptions{})
		absent := apierrors.IsNotFound(err)
		if absent {
			record = &unstructured.Unstructured{}
			record.SetGroupVersionKind(recordKind)
			record.SetNamespace(kube.Namespace)
			record.SetName(l.name)
		} else if err != nil {
			return nil, err
		}
		if err := client.checkRecord(record); err != nil {
			return nil, err
		}
		if holderOf(record) != "" {
			if seen == "" {
				seen, since = record.GetResourceVersion(), time.Now()
			}
			if record.GetResourceVersion() != seen {
				return nil, errRunning
			}
			if time.Since(since) < l.timing.expiry {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(l.timing.poll):
				}
				continue
			}
		}

		l.renewed = time.Now()
		setSpec(record, "holderIdentity", l.holder)
		setRenewTime(record)
		if absent {
			_, err = records.Create(ctx, record, metav1.CreateOptions{FieldManager: fieldManager})
		} else {
			_, err = records.Update(ctx, record, metav1.UpdateOptions{FieldManager: fieldManager})
		}
		switch {
		case err == nil:
			return l, nil
		case absent && apierrors.IsNotFound(err):
			// The first deploy of the cloud manifest applies this namespace only later.
			if err := c.createNamespace(ctx, kube.Namespace); err != nil {
				return nil, err
			}
		case !apierrors.IsConflict(err) && !apierrors.IsAlreadyExists(err):
			return nil, err
		}
	}
}

func (c *Cluster) createNamespace(ctx context.Context, name string) error {
	namespaces, err := c.resource(namespaceKind.WithVersion("v1"), "")
	if err != nil {
		return err
	}
	o := &unstructured.Unstructured{}
	o.SetGroupVersionKind(namespaceKind.WithVersion("v1"))
	o.SetName(name)
	_, err = namespaces.Create(ctx, o, metav1.CreateOptions{FieldManager: fieldManager})
	if err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create the namespace %s: %w", name, err)
	}
	return nil
}

// hold renews the lock until release is called, and cancels the context it returns
// when the lock is lost. release gives the lock up and returns errLockLost when it
// was lost before.
//
// A process that is suspended for longer than expiry can send requests after it
// resumes, until its next renewal finds the lock taken.
func (l *lock) hold(parent context.Context) (ctx context.Context, release func() error) {
	ctx, cancel := context.WithCancelCause(parent)
	lost := func() { cancel(errLockLost) }
	deadline := time.AfterFunc(time.Until(l.renewed.Add(l.timing.renewWithin)), lost)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(l.timing.renewEvery):
			}
			start := time.Now()
			attempt, stop := context.WithTimeout(ctx, l.timing.renewEvery)
			err := l.write(attempt, func(kube.Object) {})
			stop()
			if errors.Is(err, errLockLost) {
				lost()
			} else if err == nil {
				deadline.Reset(time.Until(start.Add(l.timing.renewWithin)))
			}
		}
	}()
	return ctx, func() error {
		cancel(nil)
		<-done
		deadline.Stop()
		// A canceled deploy gives its lock up too. When this fails, the lock expires.
		last, stop := context.WithTimeout(context.WithoutCancel(parent), l.timing.renewEvery)
		defer stop()
		_ = l.write(last, func(record kube.Object) {
			unstructured.RemoveNestedField(record.Object, "spec", "holderIdentity")
		})
		if errors.Is(context.Cause(ctx), errLockLost) {
			return errLockLost
		}
		return nil
	}
}

// record writes what client is about to apply. A deploy that fails halfway has
// applied some of it, so this comes before the first object.
func (l *lock) record(ctx context.Context, client Client) error {
	err := l.write(ctx, func(record kube.Object) {
		annotations := record.GetAnnotations()
		if annotations == nil {
			annotations = map[string]string{}
		}
		if semver.IsValid(client.Version) {
			annotations[annotationVersion] = client.Version
		}
		annotations[annotationCommitTime] = client.CommitTime.UTC().Format(time.RFC3339)
		record.SetAnnotations(annotations)
	})
	if err != nil {
		return fmt.Errorf("record the version of the deploy: %w", err)
	}
	return nil
}

// write changes the record and renews the lock. It returns errLockLost when
// another deploy holds the lock.
func (l *lock) write(ctx context.Context, change func(kube.Object)) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		record, err := l.records.Get(ctx, l.name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return errLockLost
		}
		if err != nil {
			return err
		}
		if holderOf(record) != l.holder {
			return errLockLost
		}
		change(record)
		setRenewTime(record)
		_, err = l.records.Update(ctx, record, metav1.UpdateOptions{FieldManager: fieldManager})
		return err
	})
}

func holderOf(record kube.Object) string {
	holder, _, _ := unstructured.NestedString(record.Object, "spec", "holderIdentity")
	return holder
}

// setRenewTime makes each write another one: the API server does not store a write
// that changes nothing, and the lock would look dead.
func setRenewTime(record kube.Object) {
	setSpec(record, "renewTime", time.Now().UTC().Format(metav1.RFC3339Micro))
}

func setSpec(record kube.Object, field, value string) {
	spec, _, _ := unstructured.NestedMap(record.Object, "spec")
	if spec == nil {
		spec = map[string]any{}
	}
	spec[field] = value
	record.Object["spec"] = spec
}
