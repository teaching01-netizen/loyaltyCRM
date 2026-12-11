#!/usr/bin/env python3
"""Media harvest: download old-site images from the content host to the lake.

Sources (complete or partial details all work; re-runs skip existing ids):
  students detail IMAGE_FILE_ID, courses detail IMAGE_ID,
  rewards detail IMAGE_FILE_ID + list RewardImage, any detail images[] URL.
Files land as harvest-lake/media/{id}.bin (+ manifest.jsonl with sha256,
content_type, source url). The content host serves /Images/{id}.{ext};
we probe no-ext, jpg, jpeg, png, gif, webp in order and keep the first hit.
Stdlib only. Refuses non-image content types (records them, keeps bytes out).
"""
import argparse, glob, hashlib, json, os, re, sys, time
import urllib.error, urllib.request
from datetime import datetime, timezone

UA = ("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 "
      "(KHTML, like Gecko) Chrome/156.0.0.0 Safari/537.36")
HOST = "https://warwick-content.humantix.cloud/Images/"
EXTS = ["", ".jpg", ".jpeg", ".png", ".gif", ".webp"]
UUID_RE = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}", re.I)

def load_env():
    env = dict(os.environ)
    try:
        for line in open(".env"):
            line = line.strip()
            if "=" in line and not line.startswith("#"):
                k, v = line.split("=", 1)
                env.setdefault(k.strip(), v.strip())
    except FileNotFoundError:
        pass
    return env

def collect_ids():
    ids = {}
    def add(i, src):
        i = (i or "").strip()
        if i and UUID_RE.fullmatch(i): ids.setdefault(i.lower(), src)
    def scan_details(entity, fields):
        for f in glob.glob(f"harvest-lake/details/{entity}/*.json"):
            d = json.load(open(f))
            fmap = {k.lower(): v for k, v in (d.get("fields") or {}).items()}
            for fld in fields:
                for e in fmap.get(fld.lower(), []):
                    add(e.get("value"), f"{entity} detail {fld}")
            for u in d.get("images") or []:
                m = UUID_RE.search(u)
                if m: add(m.group(0), f"{entity} detail img")
    scan_details("students", ["IMAGE_FILE_ID"])
    scan_details("courses", ["IMAGE_ID", "IMAGE_FILE_ID"])
    scan_details("rewards", ["IMAGE_FILE_ID"])
    # rewards list RewardImage may already be a uuid/url
    for f in sorted(glob.glob("harvest-lake/rewards/page-*.json")):
        for r in json.load(open(f))["data"]:
            v = r.get("RewardImage") or ""
            m = UUID_RE.search(v)
            if m: add(m.group(0), "rewards list RewardImage")
            elif v.strip(): add(v.strip(), "rewards list RewardImage(raw)")
    return ids

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--delay-ms", type=int, default=100)
    ap.add_argument("--out", default="harvest-lake/media")
    ap.add_argument("--limit", type=int, default=0)
    args = ap.parse_args()
    os.makedirs(args.out, exist_ok=True)
    manifest_path = os.path.join(args.out, "manifest.jsonl")
    done = set()
    if os.path.exists(manifest_path):
        for line in open(manifest_path):
            try: done.add(json.loads(line)["id"].lower())
            except Exception: pass
    ids = collect_ids()
    todo = [(i, s) for i, s in sorted(ids.items()) if i not in done]
    if args.limit: todo = todo[:args.limit]
    print(f"ids total={len(ids)} todo={len(todo)} done={len(done)}", flush=True)
    headers = {"User-Agent": UA}
    ok = miss = bad = 0
    with open(manifest_path, "a") as man:
        for img_id, src in todo:
            if args.delay_ms: time.sleep(args.delay_ms / 1000.0)
            hit = None
            for ext in EXTS:
                url = HOST + img_id + ext
                req = urllib.request.Request(url, headers=headers)
                try:
                    with urllib.request.urlopen(req, timeout=60) as r:
                        data = r.read()
                        hit = (url, r.headers.get_content_type(), data)
                        break
                except urllib.error.HTTPError as e:
                    if e.code != 404: pass
                    continue
                except Exception:
                    continue
            if not hit:
                miss += 1
                man.write(json.dumps({"id": img_id, "status": "not-found", "source": src}) + "\n"); man.flush()
                print(f"MISS {img_id} ({src})", flush=True)
                continue
            url, ctype, data = hit
            is_img = ctype.startswith("image/") or data[:4] in (b"\xff\xd8\xff\x89", b"GIF8") or data[:2] == b"\xff\xd8"
            if not is_img:
                bad += 1
                man.write(json.dumps({"id": img_id, "status": "non-image", "content_type": ctype, "url": url, "bytes": len(data)}) + "\n"); man.flush()
                print(f"NONIMAGE {img_id} ct={ctype} bytes={len(data)}", flush=True)
                continue
            dest = os.path.join(args.out, img_id + ".bin")
            tmp = dest + ".tmp"
            with open(tmp, "wb") as fh: fh.write(data)
            os.chmod(tmp, 0o600); os.rename(tmp, dest)
            ok += 1
            man.write(json.dumps({"id": img_id, "status": "ok", "url": url, "content_type": ctype,
                                  "bytes": len(data), "sha256": hashlib.sha256(data).hexdigest(),
                                  "source": src, "fetched_at": datetime.now(timezone.utc).isoformat()}) + "\n")
            man.flush()
    print(f"done ok={ok} miss={miss} nonimage={bad}")

if __name__ == "__main__":
    main()