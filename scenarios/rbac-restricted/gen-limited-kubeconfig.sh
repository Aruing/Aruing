#!/usr/bin/env bash
# scenarios/rbac-restricted/gen-limited-kubeconfig.sh
#
# 用 kubectl create token 为 ServiceAccount diagnose-sa 签发 token，
# 生成限权 kubeconfig。须在 `make lab-up NAME=rbac-restricted` 之后执行。
#
# 用法：
#   ./scenarios/rbac-restricted/gen-limited-kubeconfig.sh
#
# 输出：scenarios/.kube/rbac-restricted-limited.yaml

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
source "$REPO_ROOT/scenarios/lib/common.sh"

NAME="rbac-restricted"
CLUSTER="$(scn_cluster_name "$NAME")"
ADMIN_KUBECONFIG="$(scn_kubeconfig "$NAME")"
LIMITED_KUBECONFIG="$ARUING_SCN_KUBE_DIR/${NAME}-limited.yaml"

SA_NAME="diagnose-sa"
SA_NAMESPACE="app"

# 1. 校验 admin kubeconfig 存在
[ -f "$ADMIN_KUBECONFIG" ] || scn_die "admin kubeconfig not found: $ADMIN_KUBECONFIG. Run 'make lab-up NAME=$NAME' first."

export KUBECONFIG="$ADMIN_KUBECONFIG"

# 2. 检查 SA 是否存在
kubectl get sa "$SA_NAME" -n "$SA_NAMESPACE" >/dev/null 2>&1 || scn_die "ServiceAccount $SA_NAME not found in namespace $SA_NAMESPACE"

echo "→ Requesting token for SA $SA_NAME (valid 1 year)..."

# 3. 签发 token（k8s 1.24+ 标准 TokenRequest API；secret 注入法已废弃）
TOKEN=$(kubectl create token "$SA_NAME" -n "$SA_NAMESPACE" --duration=8760h)
[ -n "$TOKEN" ] || scn_die "failed to create token for $SA_NAME"

# 4. 获取集群 CA 与 server
CA_DATA=$(kubectl config view --raw -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')
SERVER=$(kubectl config view --raw -o jsonpath='{.clusters[0].cluster.server}')

# 5. 生成限权 kubeconfig（写临时文件后 mv 原子替换，token 从不落到 permissive 路径）
echo "→ Generating limited kubeconfig: $LIMITED_KUBECONFIG"
(
  umask 077
  TMPFILE=$(mktemp "${LIMITED_KUBECONFIG}.tmp.XXXXXX")
  cat > "$TMPFILE" <<EOF
apiVersion: v1
kind: Config
clusters:
- name: $CLUSTER
  cluster:
    certificate-authority-data: $CA_DATA
    server: $SERVER
contexts:
- name: $CLUSTER-limited
  context:
    cluster: $CLUSTER
    namespace: $SA_NAMESPACE
    user: $SA_NAME
current-context: $CLUSTER-limited
users:
- name: $SA_NAME
  user:
    token: $TOKEN
EOF
  mv "$TMPFILE" "$LIMITED_KUBECONFIG"
)

echo "✓ Limited kubeconfig created: $LIMITED_KUBECONFIG"
echo ""
echo "Usage:"
echo "  KUBECONFIG=$LIMITED_KUBECONFIG kubectl get pods -n app  # should work"
echo "  KUBECONFIG=$LIMITED_KUBECONFIG kubectl get cm -n app    # should get Forbidden"
