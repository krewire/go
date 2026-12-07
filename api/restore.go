package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/krewire/services/cloud/controlplane"
)

// RestoreTimeout bounds the restore of one workload, health probe included.
const RestoreTimeout = 30 * time.Second

// RestoreResult reports what RestoreWorkloads did for one project.
type RestoreResult struct {
	ProjectID    string
	DeploymentID string
	// Restored is true when the workload is running and routed again.
	Restored bool
	// Skipped is true when nothing was done because the project changed
	// meanwhile (for example a newer deployment already serves it).
	Skipped bool
	Port    int
	// Reason explains a failure or a skip.
	Reason string
}

// RestoreWorkloads brings back every workload the store says should be
// running: for each project whose desired state is running and whose active
// deployment is running, it relaunches the deployment's recorded artifact
// with the supervisor's isolation settings, waits for the health probe, and
// only then routes the project's hosts to the new port.
//
// A deployment whose artifact is missing, not recorded, or no longer matches
// its recorded SHA-256 is marked failed with a reason and gets no route. So
// does a deployment whose host is already routed to another project.
//
// Restore needs a persistent store. With a MemoryStore there is nothing to
// restore after a restart. It is safe to run while the API serves requests:
// a project that a newer deployment already serves is skipped.
func (s *Server) RestoreWorkloads(ctx context.Context) []RestoreResult {
	targets, err := s.store.ListRestoreTargets()
	if err != nil {
		log.Printf("restore: cannot list workloads to restore: %v", err)
		return nil
	}
	results := make([]RestoreResult, 0, len(targets))
	for _, t := range targets {
		if ctx.Err() != nil {
			break
		}
		res := s.restoreOne(ctx, t)
		switch {
		case res.Restored:
			log.Printf("restore: project %s deployment %s running on port %d", res.ProjectID, res.DeploymentID, res.Port)
		case res.Skipped:
			log.Printf("restore: project %s deployment %s skipped: %s", res.ProjectID, res.DeploymentID, res.Reason)
		default:
			log.Printf("restore: project %s deployment %s failed: %s", res.ProjectID, res.DeploymentID, res.Reason)
		}
		results = append(results, res)
	}
	return results
}

func (s *Server) restoreOne(ctx context.Context, t controlplane.RestoreTarget) RestoreResult {
	dep := t.Deployment
	res := RestoreResult{ProjectID: t.Project.ID, DeploymentID: dep.ID}

	lock := s.projectLock(t.Project.ID)
	lock.Lock()
	defer lock.Unlock()

	// Re-read under the lock: a deployment that finished while restore was
	// waiting supersedes the restore target.
	proj, err := s.store.GetProject(t.Project.TenantID, t.Project.ID)
	if err != nil {
		res.Skipped, res.Reason = true, "project no longer exists"
		return res
	}

	// A restore is a launch like any other: it goes through the same
	// admission policy as a fresh deploy, under the current isolation mode,
	// and is audited with the original deployment's provenance.
	prov := &controlplane.LaunchProvenance{Origin: controlplane.OriginAPI}
	if dep.Provenance != nil {
		prov = dep.Provenance
	}
	if err := s.admitLaunch(proj, prov); err != nil {
		_ = s.auditLaunch(ctx, proj, dep.ID, prov, "denied", fmt.Errorf("restore: %w", err))
		res.Skipped, res.Reason = true, "launch not admitted: "+err.Error()
		return res
	}
	if proj.ActiveDeploymentID != dep.ID || proj.DesiredState != controlplane.DesiredRunning {
		res.Skipped, res.Reason = true, "project has a different active deployment"
		return res
	}
	if inst, ok := s.supervisor.HealthyInstance(proj.ID); ok {
		res.Skipped, res.Reason, res.Port = true, "project is already running", inst.Port
		return res
	}

	dl := s.newDeployLog(dep.ID)
	defer dl.close()
	fail := func(reason string) RestoreResult {
		dl.fail(reason, "Restore after server restart failed: "+reason)
		res.Reason = reason
		return res
	}

	if err := verifyArtifact(dep.ArtifactPath, dep.ArtifactSHA256); err != nil {
		return fail(err.Error())
	}

	for _, h := range s.projectHosts(proj) {
		if owner := s.router.Owner(h); owner != "" && owner != proj.ID {
			return fail(fmt.Sprintf("host %s is routed to another project", h))
		}
	}

	dl.publish("info", "Restoring workload after server restart...")
	supWriter := controlplane.NewLineWriter(func(line string) {
		dl.publish("info", line)
	})
	rctx, cancel := context.WithTimeout(ctx, RestoreTimeout)
	defer cancel()
	// A fresh port is always allocated: the recorded one may now belong to
	// another process. The route moves to the new port only after the
	// health probe passes.
	if err := s.auditLaunch(ctx, proj, dep.ID, prov, "success", nil); err != nil {
		return fail(err.Error())
	}
	labels := provenanceLabels(prov)
	if labels == nil {
		labels = map[string]string{}
	}
	labels["restored"] = "true"
	inst, err := s.startWorkload(rctx, proj, dep.ID, dep.ArtifactPath, supWriter, labels)
	if err != nil {
		return fail("workload did not start: " + err.Error())
	}

	appURL := fmt.Sprintf("https://%s.%s", proj.Slug, s.baseDomain)
	dl.publish("info", fmt.Sprintf("Workload restored at %s (internal port %d)", appURL, inst.Port))
	_ = dl.batcher.Flush()
	if _, err := s.store.ActivateDeployment(dep.ID, inst.Port, appURL); err != nil {
		log.Printf("restore: cannot record port %d for deployment %s: %v", inst.Port, dep.ID, err)
	}
	res.Restored, res.Port = true, inst.Port
	return res
}

// Reasons recorded when a deployment's artifact cannot be restored.
var (
	errArtifactNotRecorded = errors.New("build artifact was not recorded (deployed before restore support); redeploy the project")
	errArtifactMissing     = errors.New("build artifact is missing; redeploy the project")
	errArtifactInvalid     = errors.New("build artifact is not an executable regular file; redeploy the project")
	errArtifactDigest      = errors.New("build artifact does not match its recorded SHA-256 (corrupt or replaced); redeploy the project")
)

// verifyArtifact checks that path is the binary that was built: an
// executable regular file (not a symlink) whose SHA-256 is wantSHA.
func verifyArtifact(path, wantSHA string) error {
	if path == "" || wantSHA == "" {
		return errArtifactNotRecorded
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return errArtifactMissing
	}
	if !fi.Mode().IsRegular() || (runtime.GOOS != "windows" && fi.Mode().Perm()&0o111 == 0) {
		return errArtifactInvalid
	}
	sum, err := fileSHA256(path)
	if err != nil {
		return errArtifactMissing
	}
	if sum != wantSHA {
		return errArtifactDigest
	}
	return nil
}

// recordArtifact returns the absolute path and SHA-256 of a built binary.
func recordArtifact(binaryPath string) (string, string, error) {
	abs, err := filepath.Abs(binaryPath)
	if err != nil {
		return "", "", err
	}
	sum, err := fileSHA256(abs)
	if err != nil {
		return "", "", err
	}
	return abs, sum, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// removeDeploymentArtifact deletes a superseded deployment's artifact
// directory. It only removes directories laid out by executeDeploy
// (<source_dir>/.krewire/dist/<deployment id>/), never a shared dist directory.
func removeDeploymentArtifact(artifactPath, depID string) {
	if artifactPath == "" || depID == "" {
		return
	}
	dir := filepath.Dir(artifactPath)
	if filepath.Base(dir) != depID || filepath.Base(filepath.Dir(dir)) != "dist" {
		return
	}
	_ = os.RemoveAll(dir)
}
