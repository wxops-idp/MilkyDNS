# Demo

`milkydns-demo.gif` and `milkydns-demo.mp4` record MilkyDNS from nothing: two new kind clusters, a fleet, a shared service, and who gets in. The steps are those of
[Try it on your machine](../../docs/docs/guides/try-it-locally.md). Above the terminal, the diagram builds up, and a dot follows each call before its answer shows.

| Chapter | You see |
|---|---|
| 1 | `make run`, `make e2e-setup`: two clusters with Traefik, and nothing between them |
| 2, 3 | an `XFleet` on the hub, and an `XCluster` in each cluster |
| 4 | the one block in cluster `a`'s own DNS |
| 5 | a pod in `a` calls a name of `gpu`: 404, nothing is shared |
| 6, 7 | an `XServiceExport` for nobody, and the same call: 403 |
| 8 | `allowedClusters: [a]`: 200 |
| 9 | a stranger without a certificate: refused in the TLS handshake |

The GIF is for the README and the docs site's home page, the video for presentations.

Every command runs for real, and `build.sh` asks for each answer a second time. The recording skips the waiting; `make` prints how long it took.

## Build

```bash
make e2e-clean stop             # the demo starts from nothing. It needs what `make demo` needs, and d2, vhs (with ttyd), ffmpeg, envsubst, python3 + Pillow
assets/demo/build.sh            # about 6 minutes: the GIF and the video, here. Never while `make e2e` runs: both use the same clusters
RECORD=0 assets/demo/build.sh   # compose the last recording again after a change of the diagram, without a cluster
FROM=5 assets/demo/build.sh     # go on recording at chapter 5, on the clusters the earlier chapters left
```

| File | What it holds |
|---|---|
| `story.py` | the chapters: their commands, and what the diagram does when each one answers. The tapes are generated from it |
| `flow.d2` | the diagram: every box and arrow, and the colours that `story.py` gives them |
| `settings.tape`, `env.sh` | the terminal's look, and its shell |
| `*.yaml`, `forward-dns.sh` | what the chapters apply |

The method comes from [PerAuth's demo](https://github.com/wxops-idp/PerAuth/tree/main/assets/demo).
