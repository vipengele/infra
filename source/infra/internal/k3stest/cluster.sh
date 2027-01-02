#!/usr/bin/env bash
# Installs the test cluster on this Linux amd64 machine, which must be a
# throwaway one: k3s with secrets encryption and without its Traefik, Linkerd
# with linkerd-cni, Traefik and cert-manager. Run it as root. It leaves the
# kubeconfig at /etc/rancher/k3s/k3s.yaml, readable by every user.
#
# Every download is checked against its SHA-256, and every container image is
# pinned: k3s's own come in its airgap archive, the others are pulled by digest
# and tagged as the manifests name them. The kubelet pulls none of them, since
# they are present and their pull policy is IfNotPresent. A manifest that names
# any other image is refused.
set -euo pipefail

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

# fetch <file> <sha256> <url>
fetch() {
  curl -sSfL --retry 3 -o "$dir/$1" "$3"
  echo "$2  $dir/$1" | sha256sum --check --quiet
}

# The images the manifests and the tests name, as <name>:<tag>@<digest>.
images=(
  cr.l5d.io/linkerd/cni-plugin:v1.7.2@sha256:bf6e3e92c922f2322da941e531b5dd10a50d33ff55d6b67c91cfb397d3ff70cd
  cr.l5d.io/linkerd/controller:edge-26.12.5@sha256:1b7dc767fb2375ac8bfb866e20ea465d63fd206214fcd034ac7d0a667b82a571
  cr.l5d.io/linkerd/proxy:edge-26.12.5@sha256:a8d3db95ce6a36dbb58e5eaeadfd2d8317eac9ce3071f63cb7225b052fc2bb20
  quay.io/jetstack/cert-manager-acmesolver:v1.22.0@sha256:e2ee200a9dbff9adc03965c64177513412deae42f7a5b838f75567b58c5b9cbb
  quay.io/jetstack/cert-manager-cainjector:v1.22.0@sha256:bdadc8b553f396f148ad62586b573f8faf47a1e4fc4891114374e1ac387aa7ca
  quay.io/jetstack/cert-manager-controller:v1.22.0@sha256:cf1702d844d598bb53e8a4dd4effe4f841b3794859283f82fb8f450dd0e46802
  quay.io/jetstack/cert-manager-webhook:v1.22.0@sha256:22153db422d5069ee492b77d62891e4b8b9ab9dd11f18eaee0ff24d4af89ee5b
  docker.io/library/traefik:v3.8.3@sha256:1b619d8d1a5b81c0669c88bb131d09e8fbf578f5105e6d4bc516121ef7db0a09
  registry.k8s.io/pause:3.10@sha256:ee6521f290b2168b6e0935a181d4cff9be1ac3f505666ef0e3c98fae8199917a
)

github=https://github.com
# ADR 0047 fixes the k3s, Linkerd, Traefik and cert-manager versions.
fetch k3s 6f549a6b19f92a3626de9490ac63ae5286504e42de05aca58de85a7d95ac0ae8 \
  "$github/k3s-io/k3s/releases/download/v1.36.8%2Bk3s1/k3s"
fetch k3s-airgap.tar.zst f4d8b877350eac327e5851826317efc9e884339d558bc842d28a112f4230b3e6 \
  "$github/k3s-io/k3s/releases/download/v1.36.8%2Bk3s1/k3s-airgap-images-amd64.tar.zst"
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
install -D -m 0644 -t /var/lib/rancher/k3s/agent/images "$dir/k3s-airgap.tar.zst"

nohup k3s server --secrets-encryption --disable=traefik --write-kubeconfig-mode=644 \
  >/var/log/k3s.log 2>&1 &

export KUBECONFIG=/etc/rancher/k3s/k3s.yaml
kubectl() { k3s kubectl "$@"; }
# apply <file or -> [kubectl flag...]
apply() {
  local image
  cat "$1" >"$dir/manifest.yaml"
  for image in $(grep -oE "(image:|-image=) *[\"']?[^\"' ]+" "$dir/manifest.yaml" | sed -E "s/^(image:|-image=) *[\"']?//"); do
    [[ " ${images[*]} " == *" $image@"* ]] || { echo "image not pinned: $image" >&2; return 1; }
  done
  kubectl apply --server-side -f "$dir/manifest.yaml" "${@:2}" >/dev/null
}
# available <namespace>
available() { kubectl -n "$1" wait --for=condition=Available deployment --all --timeout=5m; }

timeout 120 bash -c 'until k3s kubectl get nodes -o name 2>/dev/null | grep -q .; do sleep 2; done'
kubectl wait --for=condition=Ready node --all --timeout=2m

for pin in "${images[@]}"; do
  tagged=${pin%@*}
  digested=${tagged%:*}@${pin#*@}
  # A transient registry error is retried; the last failure stops the script.
  for wait in 2 5 10 0; do
    k3s ctr images pull "$digested" >/dev/null && break
    [ "$wait" -gt 0 ] || exit 1
    sleep "$wait"
  done
  k3s ctr images tag "$digested" "$tagged" >/dev/null
  # The kubelet's image garbage collection spares a pinned image.
  k3s ctr images label "$tagged" io.cri-containerd.pinned=pinned >/dev/null
done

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
"$dir/linux-amd64/helm" template traefik "$dir/traefik.tgz" --namespace traefik --include-crds \
  --set image.repository=library/traefik | apply - --namespace traefik
available traefik
