# Levier on Kubernetes

Compose stays the local development harness; this directory is the production
shape. They share the same images and the same environment variables, so nothing
in the application changes — what changes is who guarantees the process exists.

## What is here

| File | Objects | Why |
| --- | --- | --- |
| `00-namespace.yaml` | Namespace | one boundary for the whole control plane |
| `10-secrets.yaml` | Secret ×4 | database, admin token, model keys, daemon tokens |
| `20-config.yaml` | ConfigMap | the parts of `levier.yaml` that do not vary per environment |
| `30-postgres.yaml` | StatefulSet + headless Service | the data disk has to follow the instance |
| `40-levier.yaml` | Deployment + Service + NodePort | the only hub; everything dials it |

Not here yet: built-in runtimes (they need the derived-capability image and a
session volume), the ingress, and the MCP transport change.

## Apply

```sh
kind create cluster --name levier --config ../../temp/kind-levier.yaml
kubectl apply -f 00-namespace.yaml -f 10-secrets.yaml -f 20-config.yaml \
              -f 30-postgres.yaml -f 40-levier.yaml
```

## Two gotchas that cost time

**Images on kind.** `kind load docker-image` fails on Docker Desktop with
`content digest ... not found`. Copy the tar into the node and import it by hand:

```sh
docker save -o pg.tar postgres:16-alpine
docker cp pg.tar levier-control-plane:/pg.tar
docker exec levier-control-plane ctr -n k8s.io images import /pg.tar
```

**PostgreSQL on a mounted volume.** Under a non-root uid, `initdb` cannot take
ownership of the volume root (`could not change permissions ... Operation not
permitted`). `PGDATA` therefore points at a subdirectory that initdb creates
itself.

## Verify

```sh
kubectl -n levier port-forward svc/levier 18081:8080
curl localhost:18081/readyz      # {"status":"ready","database":"up"}
curl localhost:18081/healthz
curl -H 'Authorization: Bearer <admin token>' localhost:18081/admin/daemons
```

`/readyz` is the one that matters: it answers "is the database reachable", which
is exactly the condition under which this Pod should not receive traffic.

## Why one replica

gRPC streams are long-lived and kube-proxy balances per connection, so a second
replica would not spread the runtimes that are already connected — it would only
split new ones. Scaling this out needs client-side load balancing first; the
Service comment records the same constraint.
