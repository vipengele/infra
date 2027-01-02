---
about: "k3s applies a pod's NetworkPolicy only after the pod starts, so a NetworkPolicy alone leaves a new pod's traffic open"
saw:
  - source/infra/internal/namespaces/network.go
  - source/infra/internal/namespaces/network_k3s_test.go
  - docs/THREAT_MODEL.md
---

- k3s v1.36.8+k3s1 hardcodes `NetPolDefaultDeny = false` (k3s `pkg/agent/netpol/netpol.go`), and its
  kube-router fork writes a pod's rules only once the API reports the pod's IP, which is after the containers
  start. Reproduced with that controller in a network namespace, not on a full cluster.
- The k3s probe test retries until the outcomes match, so it cannot see the window.
- The cluster requirement and the known gap are in docs/THREAT_MODEL.md, "The cluster".
