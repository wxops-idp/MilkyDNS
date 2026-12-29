"""Write deploy/traefik/callercheck.yaml: Helm values that load the caller check's source, components/callercheck, into Traefik."""
import pathlib
import sys

SOURCE = pathlib.Path("components/callercheck")
TARGET = pathlib.Path("deploy/traefik/callercheck.yaml")
HEAD = """# What Traefik needs in a cluster that shares services: the caller check (ADR-004) and Gateway API. Add it to your own values:
#   helm upgrade traefik traefik --repo https://traefik.github.io/charts -n traefik -f your-values.yaml -f callercheck.yaml
# Generated from components/callercheck by `make traefik-values`: do not edit.
providers:
  kubernetesGateway:
    enabled: true
experimental:
  abortOnPluginFailure: true # without the caller check, better no gateway than an open one
  localPlugins:
    callercheck:
      moduleName: github.com/wxops-idp/MilkyDNS/callercheck
      mountPath: /plugins-local/src/github.com/wxops-idp/MilkyDNS/callercheck
      type: inlinePlugin
      source:
"""


def render() -> str:
    out = HEAD
    for name in (".traefik.yml", "go.mod", "callercheck.go"):
        lines = (SOURCE / name).read_text().rstrip("\n").split("\n")
        out += f"        {name}: |\n" + "".join(f"          {line}".rstrip() + "\n" for line in lines)
    return out


if __name__ == "__main__":
    if "--check" in sys.argv:
        if TARGET.read_text() != render():
            sys.exit(f"{TARGET} is out of date: run make traefik-values")
    else:
        TARGET.write_text(render())
