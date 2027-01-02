---
about: "Linkerd refuses to install on a cluster without the Gateway API CRDs"
saw:
  - source/infra/internal/k3stest/cluster.sh
---

- cluster.sh applies the pinned Gateway API standard CRDs before `linkerd install` (the `apply "$dir/gateway-api.yaml"` step), because k3s runs without its bundled Traefik and Linkerd does not install them.
