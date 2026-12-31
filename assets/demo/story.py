#!/usr/bin/env python3
"""The demo's script: each chapter's commands and what the diagram (flow.d2) does when each command answers.
Usage: story.py tapes | frames | kubeconfig <from> <to> | scene <n> | join; build.sh runs them in that order."""
import base64
import hashlib
import json
import math
import pathlib
import re
import shutil
import subprocess
import sys

from PIL import Image, ImageChops, ImageDraw

HERE = pathlib.Path(__file__).resolve().parent
OUT = HERE / "out"
WIDTH, DIAGRAM_H, FPS = 1400, 370, 24
SCALE = 1360 / 4690   # the widest frame (raw D2 pixels) fits WIDTH: one scale for all, so boxes never move
HOP = 0.45           # seconds a request spends on each arrow
APPEAR = 0.8         # seconds new boxes take to fade in, before the command's answer shows
GIF_SPEED = 1.4      # the GIF plays faster than the video (the video stays real time)
FADE = 0.6           # seconds each chapter takes to turn into the next
TITLE_H = 52         # the diagram's title band, which dips to white between chapters
TERMINAL_TEXT, TERMINAL_BG = (22, 418, 1377, 727), (23, 23, 23)   # where the terminal's text is, in a scene frame, and its background
PACKET = "#1a73e8"   # the dot that travels an arrow

# The diagram's arrows, as flow.d2 declares them.
EDGES = {
    "ask": "a.app -> a.dns", "fwd": "a.dns -> a.names", "out": "a.app -> a.traefik", "tls": "a.traefik -> gpu.traefik",
    "chk": "gpu.traefik -> gpu.check", "svc": "gpu.check -> gpu.svc", "res": "gpu.svc -> result", "pull": "a.list -> gpu.join",
    "str": "stranger -> gpu.traefik",
}
NODES = ["a", "a.app", "a.dns", "a.names", "a.traefik", "a.list", "gpu", "gpu.traefik", "gpu.check", "gpu.svc", "gpu.join", "stranger", "result"]
DEFAULT_LABELS = {"result": "answer", "gpu.check": "Caller check"}

CALL = "kubectl --context a exec app -- curl -s http://hello.demo.gpu.wxops.internal"
CODE = CALL + " -o /dev/null -w 'HTTP %{http_code}\\n'"
ASKED = ["ask", "fwd", "out", "tls"]   # the way of every call: the name first, then its own Traefik, then the other cluster

# A chapter: its title, the diagram at its start, and its commands. Each command's beat says what changes when it answers:
# `set` (box or arrow → class), `labels`, and `hops`, the arrows a request travels before the answer.
CHAPTERS = [
    dict(title="1  Two clusters, each with its own network", steps=[
        ("make run", dict(set={"a": "new"})),
        ("make e2e-setup", dict(set={"a": "ok", "a.traefik": "ok", "a.app": "ok", "a.dns": "ok", "gpu": "ok", "gpu.traefik": "ok", "gpu.svc": "ok"})),
    ]),
    dict(title="2  The hub keeps the list of clusters", steps=[
        ("envsubst < assets/demo/xfleet.yaml | kubectl --context a apply -f -", dict(set={"a.list": "new"})),
        ("kubectl --context a wait xfleet/wxops --for=jsonpath={.status.ready}=true --timeout=3m", dict(set={"a.list": "ok"})),
    ]),
    dict(title="3  Both join: each one pulls the list", steps=[
        ("for NAME in a gpu; do export NAME; envsubst < assets/demo/xcluster.yaml | kubectl --context $NAME apply -f -; done",
         dict(set={"gpu.join": "new", "a.names": "new", "pull": "on"})),
        ("kubectl --context gpu wait xcluster/gpu --for=condition=RoutesReady && kubectl --context gpu get xcluster | cut -c1-70",
         dict(set={"gpu.join": "ok", "a.names": "ok", "pull": "ok"})),
    ]),
    dict(title="4  The cluster's DNS forwards one zone", steps=[
        ("assets/demo/forward-dns.sh", dict(set={"a.dns": "ok", "a.names": "ok", "ask": "on", "fwd": "on"})),
    ]),
    dict(title="5  A pod calls a name: nothing is shared yet", start=dict(set={"a.app": "new", "result": "idle", "out": "idle", "tls": "idle"}), steps=[
        (CODE, dict(hops=ASKED, set={"result": "no"}, labels={"result": "404\nnot shared"})),
    ]),
    dict(title="6  gpu shares it, with nobody", steps=[
        ("cat assets/demo/share.yaml; kubectl --context gpu apply -f assets/demo/share.yaml",
         dict(set={"gpu.check": "new", "chk": "on", "svc": "on"}, labels={"gpu.check": "Caller check\nnobody"})),
        ("kubectl --context gpu -n demo wait xserviceexport/hello --for=condition=Protected --timeout=2m",
         dict(set={"gpu.check": "ok"}, labels={"gpu.check": "Caller check\nnobody"})),
    ]),
    dict(title="7  The pod calls again: it is not on the list", start=dict(set={"a.app": "new"}, labels={"gpu.check": "Caller check\nnobody"}), steps=[
        (CODE, dict(hops=[*ASKED, "chk"], set={"chk": "no", "svc": "idle", "gpu.check": "no", "result": "no"},
                    labels={"gpu.check": "Caller check\nnobody", "result": "403\nnot allowed"})),
    ]),
    dict(title="8  gpu allows cluster a", start=dict(set={"a.app": "new"}, labels={"gpu.check": "Caller check\nnobody"}), steps=[
        ("""kubectl --context gpu -n demo patch xserviceexport hello --type=merge -p '{"spec":{"allowedClusters":["a"]}}'""",
         dict(set={"gpu.check": "ok"}, labels={"gpu.check": "Caller check\nonly a"})),
        (CALL + " | grep Host", dict(hops=[*ASKED, "chk", "svc", "res"], set={"result": "ok"}, labels={"result": "200\nhello"})),
    ]),
    dict(title="9  A stranger without a certificate", start=dict(set={"stranger": "new", "str": "idle"}, labels={"gpu.check": "Caller check\nonly a"}), steps=[
        ("curl -sS --cacert _output/e2e/certs/fleet.crt --connect-to ::$GPU https://gw.gpu.wxops.internal",
         dict(hops=["str"], set={"str": "no", "stranger": "no", "gpu.traefik": "no", "result": "no"}, labels={"result": "refused\nin TLS"})),
    ]),
]


# ---- the diagram's states ----------------------------------------------------------------------------------------------------------------

def initial():
    return dict(title="MilkyDNS", cls={n: "hide" for n in [*NODES, *EDGES]}, labels={})


def apply(state, changes=None, labels=None):
    s = dict(title=state["title"], cls=dict(state["cls"]), labels=dict(state["labels"]))
    s["cls"].update(changes or {})
    s["labels"].update(labels or {})
    return s


def settle(state, chapter):
    """A chapter starts with the last one's colours calmed to grey; what was hidden stays hidden."""
    cls = {k: ("idle" if v in ("new", "ok", "no", "on") else v) for k, v in state["cls"].items()}
    labels = {k: v for k, v in state["labels"].items() if k not in DEFAULT_LABELS}
    s = dict(title=chapter["title"], cls=cls, labels=labels)
    start = chapter.get("start", {})
    return apply(s, start.get("set"), start.get("labels"))


def d2_source(state):
    q = lambda text: '"' + text.replace("\\", "\\\\").replace('"', '\\"').replace("\n", "\\n") + '"'
    lines = [(HERE / "flow.d2").read_text(), f"title.label: {q(state['title'])}"]
    for key, cls in state["cls"].items():
        if key in EDGES:
            lines.append(f"({EDGES[key]})[0].class: e-{cls}")
        else:
            lines.append(f"{key}.class: {cls}")
    for key, text in {**DEFAULT_LABELS, **state["labels"]}.items():
        lines.append(f"{key}.label: {q(text)}")
    return "\n".join(lines) + "\n"


def frame(state):
    """Render a state once (cached by its D2 source); returns the PNG fitted to the diagram's band."""
    src = d2_source(state)
    key = hashlib.sha1(src.encode()).hexdigest()[:12]
    png = OUT / "frames" / f"{key}.png"
    if not png.exists():
        png.parent.mkdir(parents=True, exist_ok=True)
        d2 = png.with_suffix(".d2")
        d2.write_text(src)
        subprocess.run(["d2", "--elk-nodeNodeBetweenLayers=30", "--elk-edgeNodeBetweenLayers=20", str(d2), str(png.with_suffix(".raw.png"))],
                       check=True, capture_output=True)
        im = Image.open(png.with_suffix(".raw.png")).convert("RGB")
        im = im.resize((round(im.width * SCALE), round(im.height * SCALE)), Image.LANCZOS)   # one scale for all: boxes never move
        canvas = Image.new("RGB", (WIDTH, DIAGRAM_H), "white")
        canvas.paste(im, (20, 8))
        canvas.save(png)
    return png


def arrows(state):
    """Each arrow's path in the frame's pixels, read from the SVG D2 renders for the same state (the same layout as its PNG)."""
    png = frame(state)
    svg = png.with_suffix(".svg")
    if not svg.exists():
        subprocess.run(["d2", "--elk-nodeNodeBetweenLayers=30", "--elk-edgeNodeBetweenLayers=20", str(png.with_suffix(".d2")), str(svg)],
                       check=True, capture_output=True)
    text = svg.read_text()
    vb = [float(v) for v in re.search(r'<svg class="[^"]*" width="[^"]*" height="[^"]*" viewBox="([^"]+)"', text).group(1).split()]
    raw_w = Image.open(png.with_suffix(".raw.png")).width
    k = raw_w / vb[2] * SCALE
    names = {}
    for key, edge in EDGES.items():
        a, b = edge.split(" -> ")
        prefix = ""
        while a.split(".")[0] == b.split(".")[0] and "." in a and "." in b:   # D2 names an arrow inside a container from there
            head = a.split(".")[0]
            prefix, a, b = prefix + head + ".", a[len(head) + 1:], b[len(head) + 1:]
        names[base64.b64encode(f"{prefix}({a} -&gt; {b})[0]".encode()).decode()] = key
    paths = {}
    for m in re.finditer(r'<g class="([A-Za-z0-9+/=]+) e-[a-z]+">', text):
        key = names.get(m.group(1))
        d = re.search(r'<path d="([^"]+)"', text[m.end():]).group(1)
        subs = re.findall(r"M[^M]+", d)[::2]                                     # the sketch draws every segment twice
        points = []
        for sub in subs:
            nums = [float(v) for v in re.findall(r"-?\d*\.?\d+(?:e-?\d+)?", sub)]
            points += [(nums[0], nums[1])] if not points else []
            points.append((nums[-2], nums[-1]))
        head = re.search(r'transform="translate\(([-\d.]+) ([-\d.]+)\)', text[m.end():])   # the arrowhead: where the arrow ends
        if head and math.dist(points[0], tuple(map(float, head.groups()))) < math.dist(points[-1], tuple(map(float, head.groups()))):
            points.reverse()
        if key:
            paths[key] = [((x - vb[0]) * k + 20, (y - vb[1]) * k + 8) for x, y in points]
    return paths


def along(points, f):
    """The point a fraction f of the way along a polyline."""
    lengths = [math.dist(a, b) for a, b in zip(points, points[1:])]
    goal = f * sum(lengths)
    for (a, b), n in zip(zip(points, points[1:]), lengths):
        if goal <= n and n:
            return a[0] + (b[0] - a[0]) * goal / n, a[1] + (b[1] - a[1]) * goal / n
        goal -= n
    return points[-1]


def draw_packets(img, packets, t):
    live = [(t0, t1, pts) for t0, t1, pts in packets if t0 <= t <= t1]
    if not live:
        return img
    img = img.copy()
    draw = ImageDraw.Draw(img)
    for t0, t1, pts in live:
        f = (t - t0) / (t1 - t0)
        for lag, r in ((0.12, 3), (0.06, 5), (0.0, 8)):                         # a short tail behind the dot
            x, y = along(pts, max(0.0, f - lag))
            draw.ellipse((x - r, y - r, x + r, y + r), fill=PACKET, outline="white", width=2 if r == 8 else 0)
    return img


def beats():
    """Every chapter's diagram, as (start state, [(beat, [hop states], final state)]), chained from an empty diagram."""
    state, out = initial(), []
    for ch in CHAPTERS:
        state = settle(state, ch)
        start, steps = state, []
        for _, beat in ch["steps"]:
            hops = []
            for edge in beat.get("hops", []):
                target = EDGES[edge].split(" -> ")[1]
                state = apply(state, {edge: "on", target: "new"})
                hops.append(state)
            passed = {k: "ok" for k, v in state["cls"].items() if hops and v in ("new", "on")}   # what the request went through
            state = apply(state, {**passed, **beat.get("set", {})}, beat.get("labels"))
            steps.append((beat, hops, state))
        out.append((start, steps))
    return out


# ---- the tapes ---------------------------------------------------------------------------------------------------------------------------

def tapes():
    for n, ch in enumerate(CHAPTERS, 1):
        prompt = "/demo \\$\\s*$/"
        lines = ["Source assets/demo/settings.tape", f"Output assets/demo/out/{n}.mp4", "",
                 "Hide", 'Type "source assets/demo/env.sh"', "Enter", f"Wait@3m {prompt}", "Show", "Sleep 800ms"]
        for i, (cmd, _) in enumerate(ch["steps"]):
            speed = "25ms" if len(cmd) > 60 else "40ms"
            lines += ["", f"Type@{speed} `{cmd}`", "Sleep 400ms",
                      "Hide", "Enter", f"Wait@20m {prompt}", "Show",       # the command runs off camera: its answer appears at once
                      "Sleep 3.5s" if i == len(ch["steps"]) - 1 else "Sleep 2.2s"]
        (OUT / f"{n}.tape").write_text("\n".join(lines) + "\n")


# ---- composing a scene -------------------------------------------------------------------------------------------------------------------

def probe(video, entry):
    return subprocess.run(["ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", entry, "-of", "csv=p=0", str(video)],
                          check=True, capture_output=True, text=True).stdout.strip()


def answers(video):
    """When each command's answer appears: frames where much of the terminal changes at once (typing changes a character at a time)."""
    w, h = 350, None
    w0, h0 = map(int, probe(video, "stream=width,height").split(","))
    h = round(h0 * w / w0)
    raw = subprocess.run(["ffmpeg", "-v", "error", "-i", str(video), "-vf", f"fps={FPS},scale={w}:{h},format=gray", "-f", "rawvideo", "-"],
                         check=True, capture_output=True).stdout
    size, times, prev = w * h, [], None
    for i in range(len(raw) // size):
        im = Image.frombytes("L", (w, h), raw[i * size:(i + 1) * size])
        if prev is not None and i / FPS > 0.3:
            changed = ImageChops.difference(im, prev).point(lambda p: 255 if p > 40 else 0).histogram()[255]
            if changed > 100 and (not times or i / FPS - times[-1] > 0.5):
                times.append(i / FPS)
        prev = im
    return times


def scene(n):
    ch, (start, steps) = CHAPTERS[n - 1], beats()[n - 1]
    clip = OUT / f"{n}.mp4"
    found = answers(clip)
    if len(found) != len(steps):
        sys.exit(f"chapter {n}: expected {len(steps)} answers in {clip.name}, found {len(found)} at {found}")

    # Hold the terminal just before each answer while the diagram moves, then let the answer appear.
    holds = [len(beat.get("hops", [])) * HOP + 0.3 if beat.get("hops") else APPEAR for beat, _, _ in steps]
    schedule, packets, shift = [(0.0, frame(start), 0.0)], [], 0.0
    for (beat, hops, final), t, hold in zip(steps, found, holds):
        s = t + shift
        if hops:
            # The request's time on each arrow follows the arrow's length (at least a moment), HOP per arrow on average.
            paths = [arrows(h)[edge] for edge, h in zip(beat["hops"], hops)]
            lengths = [max(sum(math.dist(a, b) for a, b in zip(pts, pts[1:])), 60) for pts in paths]
            starts = [s + len(hops) * HOP * sum(lengths[:i]) / sum(lengths) for i in range(len(hops) + 1)]
            schedule += [(starts[i + 1] - 0.08, frame(h), 0.12) for i, h in enumerate(hops)]   # the path lights up as the request arrives
            schedule.append((s + hold, frame(final), 0.2))
            packets += [(starts[i], starts[i + 1], pts) for i, pts in enumerate(paths)]
        else:
            schedule.append((s, frame(final), APPEAR * 0.7))
            paths = arrows(final)
            packets += [(s, s + APPEAR, paths[e]) for e, c in beat.get("set", {}).items() if c == "on" and e in paths]
        shift += hold
    duration = float(probe(clip, "format=duration")) + shift

    cuts = [0.0, *found]
    parts = len(cuts)
    graph = [f"[1:v]split={parts}" + "".join(f"[s{i}]" for i in range(parts))]
    for i in range(parts):
        end = f":end={cuts[i + 1]}" if i + 1 < parts else ""
        hold = f",tpad=stop_mode=clone:stop_duration={holds[i]}" if i + 1 < parts else ""
        graph.append(f"[s{i}]trim=start={cuts[i]}{end},setpts=PTS-STARTPTS{hold}[p{i}]")
    graph.append("".join(f"[p{i}]" for i in range(parts)) + f"concat=n={parts}:v=1:a=0,fps={FPS},scale={WIDTH}:-2,setsar=1[t]")
    graph.append("[0:v][t]vstack=inputs=2:shortest=1[v]")

    ff = subprocess.Popen(["ffmpeg", "-v", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{WIDTH}x{DIAGRAM_H}", "-r", str(FPS),
                           "-i", "-", "-i", str(clip), "-filter_complex", ";".join(graph), "-map", "[v]",
                           "-c:v", "libx264", "-pix_fmt", "yuv420p", "-r", str(FPS), str(OUT / f"scene{n}.mp4")], stdin=subprocess.PIPE)
    images, prev_img, idx = {}, None, 0
    load = lambda p: images.setdefault(p, Image.open(p).convert("RGB"))
    for i in range(int(duration * FPS) + FPS):
        t = i / FPS
        while idx + 1 < len(schedule) and schedule[idx + 1][0] <= t:
            idx += 1
        at, png, fade = schedule[idx]
        img = load(png)
        if idx > 0 and fade and t - at < fade:
            img = Image.blend(load(schedule[idx - 1][1]), img, (t - at) / fade)
        try:
            ff.stdin.write(draw_packets(img, packets, t).tobytes())
        except BrokenPipeError:   # the terminal clip ended: ffmpeg has all it needs
            break
    try:
        ff.stdin.close()
    except BrokenPipeError:
        pass
    if ff.wait():
        sys.exit(f"chapter {n}: ffmpeg failed")
    print(f"out/scene{n}.mp4  answers at {', '.join(f'{t:.1f}s' for t in found)}")


def transition(old, new, p, blank):
    """One frame between chapters, p from 0 to 1. The title dips to white, so two titles never overlap; the diagram, whose boxes stay put,
    crossfades; the terminal's text fades out to an empty terminal, then the new chapter's fades in."""
    title, term = TITLE_H, DIAGRAM_H
    via = lambda a, b, mid: Image.blend(a, mid, p * 2) if p < 0.5 else Image.blend(mid, b, p * 2 - 1)
    frame = Image.blend(old, new, p)
    box = (0, 0, WIDTH, title)
    frame.paste(via(old.crop(box), new.crop(box), Image.new("RGB", (WIDTH, title), "white")), box)
    box = (0, term, WIDTH, old.height)
    frame.paste(via(old.crop(box), new.crop(box), blank.crop(box)), box)
    return frame


def join():
    """The chapters in one video, each turning into the next (see transition), then the GIF."""
    scenes = [OUT / f"scene{n}.mp4" for n in range(1, len(CHAPTERS) + 1)]
    w, h = map(int, probe(scenes[0], "stream=width,height").split(","))
    size, k = w * h * 3, round(FADE * FPS)
    enc = subprocess.Popen(["ffmpeg", "-v", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{w}x{h}", "-r", str(FPS), "-i", "-",
                            "-c:v", "libx264", "-crf", "20", "-pix_fmt", "yuv420p", "-movflags", "+faststart", str(HERE / "milkydns-demo.mp4")], stdin=subprocess.PIPE)
    tail = []                                                  # the last k frames of the chapter before, held back for the transition
    for n, scene in enumerate(scenes):
        dec = subprocess.Popen(["ffmpeg", "-v", "error", "-i", str(scene), "-f", "rawvideo", "-pix_fmt", "rgb24", "-"], stdout=subprocess.PIPE)
        held, i = [], 0
        while (raw := dec.stdout.read(size)) and len(raw) == size:
            img = Image.frombytes("RGB", (w, h), raw)
            if i < len(tail):                                  # this chapter's first frames, turning out of the last one's
                if i == 0:
                    blank = img.copy()
                    ImageDraw.Draw(blank).rectangle(TERMINAL_TEXT, fill=TERMINAL_BG)
                img = transition(tail[i], img, (i + 1) / (len(tail) + 1), blank)
            held.append(img)
            if len(held) > k:
                enc.stdin.write(held.pop(0).tobytes())
            i += 1
        dec.wait()
        tail = held if n + 1 < len(scenes) else []
        for img in ([] if tail else held):
            enc.stdin.write(img.tobytes())
    enc.stdin.close()
    if enc.wait():
        sys.exit("join: ffmpeg failed")
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", str(HERE / "milkydns-demo.mp4"), "-vf",
                    f"setpts=PTS/{GIF_SPEED},fps=12,scale=1200:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=96:stats_mode=diff[p];"
                    "[b][p]paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle",
                    str(HERE / "milkydns-demo.gif")], check=True)
    site = HERE.parent.parent / "docs" / "assets" / "images"
    if site.is_dir():
        shutil.copyfile(HERE / "milkydns-demo.mp4", site / "milkydns-demo.mp4")   # the docs site plays the video; the README shows the GIF
        subprocess.run(["ffmpeg", "-v", "error", "-y", "-sseof", "-0.6", "-i", str(OUT / "scene8.mp4"), "-frames:v", "1", "-q:v", "3",
                        str(site / "milkydns-demo.jpg")], check=True)               # what it shows before it plays: the call that succeeds


def kubeconfig(setup, target):
    """One kubeconfig with the contexts a and gpu, from the two that `make e2e-setup` leaves."""
    merged = {"apiVersion": "v1", "kind": "Config", "clusters": [], "users": [], "contexts": []}
    for name, file in (("a", "hub"), ("gpu", "gpu")):
        one = json.loads(subprocess.run(["kubectl", "--kubeconfig", f"{setup}/{file}.kubeconfig", "config", "view", "--raw", "-o", "json"],
                                        check=True, capture_output=True, text=True).stdout)
        merged["clusters"].append({"name": name, "cluster": one["clusters"][0]["cluster"]})
        merged["users"].append({"name": name, "user": one["users"][0]["user"]})
        merged["contexts"].append({"name": name, "context": {"cluster": name, "user": name}})
    path = pathlib.Path(target)
    path.touch(mode=0o600)
    path.write_text(json.dumps(merged))


if __name__ == "__main__":
    cmd = sys.argv[1] if len(sys.argv) > 1 else ""
    if cmd == "tapes":
        tapes()
    elif cmd == "frames":
        for start, steps in beats():
            frame(start)
            for _, hops, final in steps:
                [frame(h) for h in hops]
                frame(final)
        print(f"{len(list((OUT / 'frames').glob('*.d2')))} diagram frames in out/frames")
    elif cmd == "scene":
        scene(int(sys.argv[2]))
    elif cmd == "kubeconfig":
        kubeconfig(sys.argv[2], sys.argv[3])
    elif cmd == "join":
        join()
    else:
        sys.exit(__doc__)
