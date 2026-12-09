#!/usr/bin/env python3
"""Turn this template into one Crossplane project. Run once, from the repository root; it removes itself (scripts/) when done.

Replaces the template's placeholders everywhere (MyProject, myproject, my-org, the API group, the package, the URLs), writes the project's README,
and runs the docs site's bootstrap (docs/scripts/bootstrap.py) for its name, URLs, colours and images.

Example:
  python3 scripts/bootstrap.py --name DARPlane --repo https://github.com/wxops-idp/DARPlane --group wxops.cloud --languages go,kcl \\
      --tagline "The application plane for Kubernetes" --icon ~/Pictures/darplane.png --primary "#0f4c81" --accent "#ffb703"
"""
import argparse
import os
import re
import shutil
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
LANGUAGES = ("go", "python", "kcl")  # the bindings `crossplane project build` generates into schemas/, one per language the functions use
SKIP_DIRS = {".git", "_output", "schemas", "scripts", os.path.join("docs", "assets"), os.path.join("docs", "_site"),
             os.path.join("docs", "vendor"), os.path.join("docs", ".jekyll-cache")}


def text_files():
    for base, dirs, files in os.walk(ROOT):
        rel = os.path.relpath(base, ROOT)
        dirs[:] = [d for d in dirs if os.path.normpath(os.path.join(rel, d)) not in SKIP_DIRS]
        for f in files:
            path = os.path.join(base, f)
            try:
                with open(path, encoding="utf-8") as fh:
                    yield path, fh.read()
            except (UnicodeDecodeError, OSError):
                continue


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--name", required=True, help="the project's display name, e.g. DARPlane")
    p.add_argument("--repo", required=True, help="the GitHub repository URL, e.g. https://github.com/wxops-idp/DARPlane")
    p.add_argument("--group", required=True, help="the API group of every kind, e.g. wxops.cloud")
    p.add_argument("--tagline", default="", help="one line that says what the project does")
    p.add_argument("--package", help="the Configuration package; default ghcr.io/<owner>/<name in lowercase>")
    p.add_argument("--copyright", help='the LICENSE copyright line, e.g. "2026 Your Name"')
    p.add_argument("--languages", default="go", help="the functions' languages, comma-separated, from go, python, kcl (default: go)")
    docs = p.add_argument_group("docs site (passed to docs/scripts/bootstrap.py)")
    docs.add_argument("--url", help="site origin; default https://<owner>.github.io")
    docs.add_argument("--baseurl", help="path under the origin; default /<repository name>")
    docs.add_argument("--description", default="")
    docs.add_argument("--hub-url", default="")
    for opt in ("--primary", "--accent", "--link", "--icon", "--social"):
        docs.add_argument(opt)
    args = p.parse_args()

    os.chdir(ROOT)
    with open("crossplane-project.yaml", encoding="utf-8") as fh:
        if "name: myproject" not in fh.read():
            sys.exit("bootstrap: crossplane-project.yaml is no longer the template's — already bootstrapped")
    m = re.match(r"^https://github\.com/([^/]+)/([^/]+?)/?$", args.repo)
    if not m:
        sys.exit("bootstrap: --repo must look like https://github.com/<owner>/<name>")
    owner, repo = m.groups()
    languages = [x.strip() for x in args.languages.split(",") if x.strip()]
    unknown = sorted(set(languages) - set(LANGUAGES))
    if unknown or not languages:
        sys.exit(f"bootstrap: --languages takes {', '.join(LANGUAGES)}, got {args.languages!r}")
    languages = [x for x in LANGUAGES if x in languages]
    slug = re.sub(r"[^a-z0-9-]+", "-", args.name.lower()).strip("-")
    package = args.package or f"ghcr.io/{owner.lower()}/{slug}"
    url = (args.url or f"https://{owner.lower()}.github.io").rstrip("/")
    if args.baseurl is None:
        baseurl = "/" + repo
    else:
        baseurl = "/" + args.baseurl.strip("/") if args.baseurl.strip("/") else ""
    tagline = args.tagline or f"{args.name}, a Crossplane project."

    replacements = [
        ("myproject.example.com", args.group),
        ("ghcr.io/my-org/myproject", package),
        ("https://my-org.github.io/myproject", url + baseurl),
        ("my-org.github.io/myproject", (url + baseurl).replace("https://", "")),
        ("github.com/my-org/myproject", args.repo.replace("https://", "").rstrip("/")),
        ("my-org/myproject", f"{owner}/{repo}"),
        ("One line that says what MyProject does.", tagline),
        ("MyProject", args.name),
        ("myproject", slug),
    ]
    if args.copyright:
        replacements.append(("[yyyy] [name of copyright owner]", args.copyright))
    changed = []
    for path, text in text_files():
        new = text
        for old, value in replacements:
            new = new.replace(old, value)
        if new != text:
            with open(path, "w", encoding="utf-8") as fh:
                fh.write(new)
            changed.append(os.path.relpath(path, ROOT))

    with open("crossplane-project.yaml", encoding="utf-8") as fh:
        project = fh.read()
    block = "  schemas:\n    languages:\n" + "".join(f"    - {x}\n" for x in languages)
    project, n = re.subn(r"^  schemas:\n    languages:\n(?:    - [a-z]+\n)+", lambda _: block, project, flags=re.M)
    if n != 1:
        sys.exit("bootstrap: spec.schemas.languages not found in crossplane-project.yaml")
    with open("crossplane-project.yaml", "w", encoding="utf-8") as fh:
        fh.write(project)

    readme = open(os.path.join("scripts", "README.project.md"), encoding="utf-8").read()
    for old, value in replacements:
        readme = readme.replace(old, value)
    with open("README.md", "w", encoding="utf-8") as fh:
        fh.write(readme)

    cmd = [sys.executable, os.path.join("docs", "scripts", "bootstrap.py"), "--name", args.name, "--tagline", tagline, "--url", url,
           "--baseurl", baseurl, "--repo", args.repo, "--hub-url", args.hub_url, "--description", args.description]
    for opt in ("primary", "accent", "link", "icon", "social"):
        if getattr(args, opt):
            cmd += ["--" + opt, getattr(args, opt)]
    subprocess.run(cmd, check=True)

    shutil.rmtree("scripts")
    print(f"\nBootstrapped {args.name}: API group {args.group}, package {package}, languages {', '.join(languages)}, docs {url}{baseurl}/")
    print(f"  placeholders replaced in {len(changed)} files; README.md written; scripts/ removed")
    print("Next: make build (then commit schemas/), make run && make e2e, and push. See CONTRIBUTING.md.")


if __name__ == "__main__":
    main()
