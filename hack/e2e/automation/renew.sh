#!/usr/bin/env bash
# Prints what one cluster needs so that cert-manager renews its certificate: how it logs in to OpenBao, and what it asks for.
# $1: the cluster. $2: OpenBao's address. $3: the Secret to write. $4: one more DNS name, for the hub.
set -euo pipefail
CLUSTER=$1 SERVER=$2 SECRET=$3 MORE=${4:-}
cat <<Y
apiVersion: v1
kind: ServiceAccount
metadata:
  name: renew
  namespace: milkydns-system
---
# cert-manager may ask for tokens of this ServiceAccount, and of no other.
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: renew
  namespace: milkydns-system
rules:
  - apiGroups: [""]
    resources: ["serviceaccounts/token"]
    resourceNames: ["renew"]
    verbs: ["create"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: renew
  namespace: milkydns-system
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: renew
subjects:
  - kind: ServiceAccount
    name: cert-manager
    namespace: cert-manager
---
apiVersion: cert-manager.io/v1
kind: Issuer
metadata:
  name: openbao
  namespace: milkydns-system
spec:
  vault:
    server: $SERVER
    path: pki/sign/$CLUSTER
    auth:
      kubernetes:
        mountPath: /v1/auth/$CLUSTER
        role: renew
        serviceAccountRef:
          name: renew
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: $SECRET
  namespace: milkydns-system
spec:
  secretName: $SECRET
  commonName: $CLUSTER
  uris:
    - spiffe://wxops.internal/cluster/$CLUSTER
  dnsNames:
    - gw.$CLUSTER.wxops.internal${MORE:+
    - $MORE}
  usages: [client auth, server auth, digital signature]
  duration: 1h # the shortest that cert-manager allows, renewed after five minutes
  renewBefore: 55m
  privateKey:
    algorithm: ECDSA
    size: 256
  issuerRef:
    name: openbao
Y
