#!/usr/bin/env bash
# Installs the test cluster on this Linux amd64 machine, which must be a
# throwaway one: k3s with secrets encryption and without its Traefik, Linkerd
# with linkerd-cni, Traefik and cert-manager. Run it as root. It leaves the
# kubeconfig at /etc/rancher/k3s/k3s.yaml, readable by every user.
#
# Every download is checked against its SHA-256. The container images are the
# ones those downloads name, by tag.
set -euo pipefail

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

# fetch <file> <sha256> <url>
fetch() {
  curl -sSfL --retry 3 -o "$dir/$1" "$3"
  echo "$2  $dir/$1" | sha256sum --check --quiet
}

github=https://github.com
# ADR 0047 fixes the k3s, Linkerd, Traefik and cert-manager versions.
fetch k3s 6f549a6b19f92a3626de9490ac63ae5286504e42de05aca58de85a7d95ac0ae8 \
  "$github/k3s-io/k3s/releases/download/v1.36.8%2Bk3s1/k3s"
fetch linkerd c140f9b376790810f72402cbdfdd36a1a4d44eebcb99ff05daf2477a62359838 \
  $github/linkerd/linkerd2/releases/download/edge-26.12.5/linkerd2-cli-edge-26.12.5-linux-amd64
fetch gateway-api.yaml 356c2b8e286a964dc20995435659ad1095386329974793af10bbfe3eff977fe5 \
  $github/kubernetes-sigs/gateway-api/releases/download/v1.6.3/standard-install.yaml
fetch cert-manager.yaml 31988d40b809e2a07393c3fbcb954601bc262fb50e2c6bfb394f8acf57a348fd \
  $github/cert-manager/cert-manager/releases/download/v1.22.0/cert-manager.yaml
fetch helm.tar.gz 6cdf79e68da335e67f615c89c9ff090ff4733dbfef5ee8fd5f93ffbdd7460656 \
  https://get.helm.sh/helm-v4.3.3-linux-amd64.tar.gz
# Chart 43.4.0 is Traefik 3.8.3.
fetch traefik.tgz 5a76c662e184b27149eb920fdefe45a1cc32f8bd564fbaa5b861f5112daa9233 \
  https://traefik.github.io/charts/traefik/traefik-43.4.0.tgz

install -m 0755 "$dir/k3s" "$dir/linkerd" /usr/local/bin/
tar -xzf "$dir/helm.tar.gz" -C "$dir" linux-amd64/helm

nohup k3s server --secrets-encryption --disable=traefik --write-kubeconfig-mode=644 \
  >/var/log/k3s.log 2>&1 &

export KUBECONFIG=/etc/rancher/k3s/k3s.yaml
kubectl() { k3s kubectl "$@"; }
apply() { kubectl apply --server-side -f "$@" >/dev/null; }
# available <namespace>
available() { kubectl -n "$1" wait --for=condition=Available deployment --all --timeout=5m; }

timeout 120 bash -c 'until k3s kubectl get nodes -o name 2>/dev/null | grep -q .; do sleep 2; done'
kubectl wait --for=condition=Ready node --all --timeout=2m

apply "$dir/gateway-api.yaml"
linkerd install-cni \
  --dest-cni-bin-dir /var/lib/rancher/k3s/data/cni \
  --dest-cni-net-dir /var/lib/rancher/k3s/agent/etc/cni/net.d | apply -
kubectl -n linkerd-cni rollout status daemonset/linkerd-cni --timeout=5m
linkerd install --crds | apply -
linkerd install --linkerd-cni-enabled | apply -
available linkerd

apply "$dir/cert-manager.yaml"
available cert-manager

kubectl create namespace traefik
kubectl annotate namespace traefik linkerd.io/inject=enabled
"$dir/linux-amd64/helm" template traefik "$dir/traefik.tgz" --namespace traefik --include-crds |
  kubectl apply --server-side --namespace traefik -f - >/dev/null
available traefik
