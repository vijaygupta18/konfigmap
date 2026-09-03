<p align="center">
  <h1 align="center">konfigmap</h1>
  <p align="center"><strong>Version control for Kubernetes ConfigMaps</strong></p>
  <p align="center">Automatic versioning &bull; Instant rollback &bull; Canary config rollouts &bull; Garbage collection</p>
  <p align="center">
    <a href="https://github.com/vijaygupta18/konfigmap/actions/workflows/test.yml"><img alt="Tests" src="https://github.com/vijaygupta18/konfigmap/actions/workflows/test.yml/badge.svg?branch=master"></a>
    <a href="https://github.com/vijaygupta18/konfigmap/actions/workflows/lint.yml"><img alt="Lint" src="https://github.com/vijaygupta18/konfigmap/actions/workflows/lint.yml/badge.svg?branch=master"></a>
    <a href="https://github.com/vijaygupta18/konfigmap/actions/workflows/test-e2e.yml"><img alt="E2E Tests" src="https://github.com/vijaygupta18/konfigmap/actions/workflows/test-e2e.yml/badge.svg?branch=master"></a>
    <a href="https://goreportcard.com/report/github.com/vijaygupta18/konfigmap"><img alt="Go Report Card" src="https://goreportcard.com/badge/github.com/vijaygupta18/konfigmap"></a>
    <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue.svg"></a>
  </p>
</p>

---

```
$ kubectl konfigmap status my-app-config
  ConfigMap:    my-app-config
  Namespace:    default
  Version:      7 (applied 3m ago)
  Canary:       none
  Workloads:    Deployment/my-app, StatefulSet/my-app-cache

$ kubectl konfigmap diff my-app-config 6 7
  database.url:  postgres://prod:5432/mydb  (unchanged)
  cache.ttl:     300 -> 30                   (changed)
  log.level:     info -> debug               (changed)
+ new.key:       some-value                  (added)

$ kubectl konfigmap rollback my-app-config 6
  ConfigMap my-app-config restored to v7 -> v6
  Rolling restart triggered for Deployment/my-app
  Rolling restart triggered for StatefulSet/my-app-cache
  Rollback recorded as v8 (contents of v6)
```

## The Problem

When you update a ConfigMap in Kubernetes:

- **No automatic restart** -- Pods keep running with stale config
- **Rollback doesn't work** -- `kubectl rollout undo` reverts the Deployment but **leaves the broken ConfigMap in place**
- **No history** -- No way to see what changed, when, or by whom
- **No gradual rollout** -- Config changes hit all pods simultaneously

This has been an [open issue](https://github.com/kubernetes/kubernetes/issues/22368) in Kubernetes since **2016** with 296+ comments.

## What konfigmap Does

| Feature | How |
|---|---|
| **Auto-versioning** | Every ConfigMap change creates an immutable snapshot |
| **Instant rollback** | Restore any previous version with one command |
| **Canary rollouts** | Roll config to 10% of pods first, health-check, then expand |
| **Auto-rollback** | Failed health checks automatically revert the change |
| **Version diffing** | See exactly what changed between any two versions |
| **Garbage collection** | Old versions cleaned up automatically |
| **Full audit trail** | Who changed what, when, which keys |

## Quick Start

### Install

```bash
# Helm
helm install konfigmap deploy/helm/konfigmap/

# Or Kustomize
kubectl apply -k deploy/kustomize/overlays/production/
```

### Start Managing a ConfigMap

```bash
# Opt-in a ConfigMap (auto-detects which Deployments use it)
kubectl konfigmap init my-app-config
```

That's it. Every change to `my-app-config` is now versioned, and bound workloads are automatically restarted.

### Enable Canary Rollouts

```yaml
apiVersion: konfigmap.io/v1alpha1
kind: ManagedConfigMap
metadata:
  name: my-app-config
spec:
  configMapRef:
    name: my-app-config
  workloadBindings:
    - kind: Deployment
      name: my-app
  retention:
    snapshots: 10
    diffHistory: 50
  canary:
    enabled: true
    steps:
      - percentage: 10
        pauseDuration: 2m
      - percentage: 50
        pauseDuration: 5m
      - percentage: 100
    healthCheck:
      endpoint: /healthz
      port: 8080
      intervalSeconds: 10
      successThreshold: 3
      failureThreshold: 2
    autoRollback: true
```

## Architecture

```
                    +------------------------------------------+
                    |         konfigmap-controller              |
                    |         (leader-elected, HA)              |
                    |                                          |
                    |  +----------+ +----------+ +------+     |
                    |  | ConfigMap| |  Canary  | |  GC  |     |
                    |  |Reconciler| |Reconciler| | Rec. |     |
                    |  +----+-----+ +----+-----+ +--+---+     |
                    |       |            |          |          |
                    |  +----+------------+----------+------+  |
                    |  |        Shared Informer Cache       |  |
                    |  +-----------------------------------+  |
                    |                                          |
                    |  +----------+  +----------+             |
                    |  | Metrics  |  | Webhook  |             |
                    |  | :8080    |  | :9443    |             |
                    |  +----------+  +----------+             |
                    +------------------------------------------+
                         |              |              |
                         v              v              v
                    ConfigMaps   ManagedConfigMaps  ConfigMapSnapshots
                    (labeled)       (policy)          (versions)
```

**Dual-CRD design:**
- **ManagedConfigMap** -- Policy: what to manage, retention rules, canary config
- **ConfigMapSnapshot** -- Version data: full snapshots + compressed JSON diffs

**Three reconciliation loops:**
- **ConfigMap Reconciler** -- Watches labeled ConfigMaps, creates versioned snapshots on change
- **Canary Reconciler** -- Manages progressive rollout with health checks and auto-rollback
- **GC Reconciler** -- Converts old snapshots to diffs, deletes expired versions

## CLI Reference

| Command | Description |
|---|---|
| `kubectl konfigmap init <name>` | Label ConfigMap, auto-detect workloads, create initial snapshot |
| `kubectl konfigmap status <name>` | Show version, canary state, bound workloads |
| `kubectl konfigmap history <name>` | List all versions with timestamps and changed keys |
| `kubectl konfigmap diff <name> <v1> <v2>` | Show key-level diff between two versions (e.g. `diff my-config 6 7`) |
| `kubectl konfigmap rollback <name> <version>` | Rollback to a specific version (recorded as a new version) |
| `kubectl konfigmap inspect <name> <version>` | Show full data for a version |
| `kubectl konfigmap canary status <name>` | Show canary rollout progress |
| `kubectl konfigmap canary pause <name>` | Pause an active canary rollout |
| `kubectl konfigmap canary promote <name>` | Skip to 100%, promote canary |
| `kubectl konfigmap canary abort <name>` | Abort canary, rollback |
| `kubectl konfigmap gc <name>` | Manually trigger garbage collection |

All commands accept `-n/--namespace` (default: `default`). Versions are plain integers.

## How Canary Works

Instead of updating all pods at once, konfigmap creates a separate canary Deployment:

```
Before:   deployment/my-app (10 replicas) -> ConfigMap v6

Step 1:   deployment/my-app (9 replicas)        -> ConfigMap v6
          deployment/my-app-canary (1 replica)   -> ConfigMap v7
          [ health check for 2m ]

Step 2:   deployment/my-app (5 replicas)        -> ConfigMap v6
          deployment/my-app-canary (5 replicas)  -> ConfigMap v7
          [ health check for 5m ]

Promote:  deployment/my-app (10 replicas)       -> ConfigMap v7
          deployment/my-app-canary              -> deleted
```

If health checks fail at any step, the canary is deleted and the original is fully restored.

## Versioning Strategy

Hybrid approach balancing rollback speed with storage efficiency:

- **Recent versions** (last N, default 10) -- Full snapshots for instant rollback
- **Older versions** (next M, default 50) -- Compressed as forward JSON diffs for audit trail
- **Beyond retention** -- Automatically garbage collected

## Supported Workloads

| Workload | Versioning | Rollback | Canary |
|---|---|---|---|
| Deployment | Yes | Yes | Yes |
| StatefulSet | Yes | Yes | Planned (partition-based) |
| DaemonSet | Yes | Yes | Planned (node selector) |
| CronJob | Yes | Yes | N/A (immediate apply) |
| Job | Yes | Yes | N/A (immutable) |

## Observability

### Prometheus Metrics

Exposed on `:8080/metrics`:

```
konfigmap_versions_total              # ConfigMap versions created
konfigmap_current_version             # Current active version
konfigmap_rollbacks_total             # Rollbacks (manual vs auto-canary)
konfigmap_canary_in_progress          # Active canary rollouts
konfigmap_canary_successes_total      # Successful canary rollouts
konfigmap_canary_failures_total       # Failed canary rollouts
konfigmap_gc_runs_total               # Garbage collection cycles
konfigmap_reconcile_duration_seconds  # Reconciler performance
```

### Kubernetes Events

```
Normal   Versioned       ConfigMap my-config versioned: v6 -> v7. Changed keys: [cache.ttl]
Normal   CanaryStarted   Canary rollout started for my-config v7: step 1/3 (10%)
Warning  CanaryFailed    Canary failed at step 1: health check failure. Auto-rolled back to v6.
Normal   GCCompleted     GC: converted 3 snapshots to diffs, deleted 5 expired diffs
```

### Grafana Dashboard

Included in the Helm chart. Enable with `grafanaDashboard.enabled: true` in values.

## No Changes Required To Your Deployments

konfigmap is **non-invasive**:

1. Watches ConfigMaps (not your Deployments)
2. Adds a checksum annotation to trigger rolling restarts
3. Creates temporary canary Deployments (auto-cleaned after promotion/rollback)

Your existing YAML, CI/CD pipelines, and workflows stay exactly the same.

## Why Not Just Use...

| Tool | What it does | What's missing |
|---|---|---|
| **Stakater Reloader** | Restarts pods on ConfigMap change | No versioning, no rollback, no canary |
| **Helm checksum** | Triggers restart via annotation | Only within same chart, no rollback |
| **Kustomize configMapGenerator** | Hash-based immutable naming | Generates garbage, no rollback, no canary |
| **gopaddle Configurator** | CRD-based versioning | Limited adoption, no canary |

konfigmap combines versioning + rollback + canary + GC in one tool.

## Configuration

### Helm Values

| Value | Default | Description |
|---|---|---|
| `replicaCount` | `2` | Controller replicas |
| `leaderElect` | `true` | Leader election for HA |
| `gcInterval` | `5m` | GC run interval |
| `maxConfigMapSize` | `512Ki` | Max ConfigMap size to version |
| `serviceMonitor.enabled` | `false` | Create Prometheus ServiceMonitor |
| `grafanaDashboard.enabled` | `false` | Create Grafana dashboard ConfigMap |

## Development

```bash
# Build controller + CLI
make build
go build -o bin/kubectl-konfigmap cmd/kubectl-konfigmap/main.go

# Run all tests
go test ./... -count=1

# Build Docker image
make docker-build IMG=konfigmap:dev

# Install CRDs
make install

# Deploy to cluster
make deploy IMG=konfigmap:dev
```

## Motivation

Kubernetes [issue #22368](https://github.com/kubernetes/kubernetes/issues/22368) has been open since March 2016 -- over 10 years. Real production incidents continue to happen:

- **Stytch (2023):** Deleted `aws-auth` ConfigMap caused 14-17 min full outage
- **Common pattern:** Bad ConfigMap pushed, `rollout undo` doesn't help because it doesn't revert the ConfigMap

konfigmap solves this at the operator level, without waiting for upstream Kubernetes changes.

## License

Apache License 2.0 — see [LICENSE](LICENSE).
