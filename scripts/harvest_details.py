#!/usr/bin/env python3
"""Detail-page harvester for the old Warwick site (companion to cmd/harvest).

The list endpoints (Go tool) give display rows; the authoritative fields for
several entities live on server-rendered Edit pages and per-course/per-session
JSON endpoints. This stdlib-only script fetches those read-only, extracts
form fields / JS vars / JSON rows, and writes one JSON file per record into
harvest-lake/details/<entity>/ with a manifest line per file. Re-running is
idempotent: existing files are skipped, so a re-run after cutover only fetches
deltas. Delay between requests is configurable (default 120ms); the old
ASP.NET app is single-tenant-hosted, so be a polite client.

Nothing here calls a mutating endpoint (no Delete/ChangeStatus/Add* POSTs).
Credentials: .env OLD_SITE_* (same file as cmd/harvest).
"""
import argparse, hashlib, http.cookiejar, json, os, re, sys, time
import urllib.error, urllib.parse, urllib.request
from datetime import datetime, timezone
from html.parser import HTMLParser

UA = ("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 "
      "(KHTML, like Gecko) Chrome/156.0.0.0 Safari/537.36")

def load_env(path=".env"):
    env = dict(os.environ)
    try:
        for line in open(path):
            line = line.strip()
            if "=" in line and not line.startswith("#"):
                k, v = line.split("=", 1)
                env.setdefault(k.strip(), v.strip())
    except FileNotFoundError:
        pass
    return env

class Client:
    def __init__(self, base, user, password, delay_s):
        self.base = base.rstrip("/")
        self.user, self.password = user, password
        self.delay = delay_s
        self.cj = http.cookiejar.CookieJar()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.cj))
        self.op.addheaders = [("User-Agent", UA)]
        self.login()

    def _open(self, req):
        if self.delay:
            time.sleep(self.delay)
        try:
            with self.op.open(req, timeout=90) as r:
                return r.status, r.read()
        except urllib.error.HTTPError as e:
            return e.code, e.read()

    def login(self):
        data = urllib.parse.urlencode({"email": self.user, "password": self.password}).encode()
        req = urllib.request.Request(self.base + "/admin/", data=data, method="POST")
        req.add_header("Content-Type", "application/x-www-form-urlencoded")
        st, _ = self._open(req)
        if st != 200:
            raise SystemExit(f"login failed: http {st}")

    def get(self, path):
        req = urllib.request.Request(self.base + path)
        req.add_header("Referer", self.base + "/admin/")
        st, body = self._open(req)
        if st == 200 and (b"Runtime Error" in body):
            self.login()
            req = urllib.request.Request(self.base + path)
            req.add_header("Referer", self.base + "/admin/")
            st, body = self._open(req)
        return st, body

    def post_dt(self, path, cols, extra, length=1000):
        d = {"draw": "1", "start": "0", "length": str(length),
             "search[value]": "", "search[regex]": "false",
             "order[0][column]": "0", "order[0][dir]": "asc"}
        for i, c in enumerate(cols):
            d[f"columns[{i}][data]"] = c; d[f"columns[{i}][name]"] = c
            d[f"columns[{i}][searchable]"] = "true"; d[f"columns[{i}][orderable]"] = "true"
            d[f"columns[{i}][search][value]"] = ""; d[f"columns[{i}][search][regex]"] = "false"
        d.update(extra)
        req = urllib.request.Request(self.base + path, data=urllib.parse.urlencode(d).encode(), method="POST")
        req.add_header("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
        req.add_header("X-Requested-With", "XMLHttpRequest")
        req.add_header("Accept", "application/json, text/javascript, */*; q=0.01")
        req.add_header("Referer", self.base + "/admin/")
        st, body = self._open(req)
        if st != 200:
            self.login()
            req = urllib.request.Request(self.base + path, data=urllib.parse.urlencode(d).encode(), method="POST")
            req.add_header("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
            req.add_header("X-Requested-With", "XMLHttpRequest")
            req.add_header("Accept", "application/json, text/javascript, */*; q=0.01")
            req.add_header("Referer", self.base + "/admin/")
            st, body = self._open(req)
        if st != 200:
            raise RuntimeError(f"POST {path} http {st}: {body[:160]!r}")
        return json.loads(body.decode("utf-8", "replace"))

class FormParser(HTMLParser):
    """Collect input/select/textarea fields (name -> [values]) and img srcs."""
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.fields = {}   # name -> list of {value, checked?, type}
        self.images = []
        self._textarea = None
        self._select = None
        self._option = None
    def _add(self, name, entry):
        if name:
            self.fields.setdefault(name, []).append(entry)
    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag == "input":
            self._add(a.get("name"), {"type": a.get("type", "text"), "value": a.get("value", ""), "checked": "checked" in a})
        elif tag == "textarea":
            self._textarea = a.get("name")
            if self._textarea: self.fields.setdefault(self._textarea, []).append({"type": "textarea", "value": ""})
        elif tag == "select":
            self._select = a.get("name") or a.get("id")
            if self._select: self.fields.setdefault(self._select, []).append({"type": "select", "options": []})
        elif tag == "option" and self._select is not None:
            self._option = {"value": a.get("value", ""), "selected": "selected" in a, "text": ""}
            self.fields[self._select][-1]["options"].append(self._option)
        elif tag == "img":
            src = a.get("src", "")
            if src and "theme" not in src and "Logo" not in src and "favicon" not in src and "imgs/Warwick" not in src:
                self.images.append(src)
    def handle_data(self, data):
        if self._textarea and self.fields.get(self._textarea):
            self.fields[self._textarea][-1]["value"] += data
        elif self._option is not None:
            self._option["text"] += data
    def handle_endtag(self, tag):
        if tag == "textarea": self._textarea = None
        elif tag == "select": self._select = None; self._option = None
        elif tag == "option": self._option = None

def parse_form(html):
    p = FormParser(); p.feed(html); return p.fields, p.images

def lake_rows(name):
    rows = []
    import glob
    for f in sorted(glob.glob(f"harvest-lake/{name}/page-*.json")):
        rows += json.load(open(f))["data"]
    return rows

class Sink:
    def __init__(self, lake):
        self.lake = lake
        self.counts = {}
    def path(self, entity, key):
        d = os.path.join(self.lake, "details", entity)
        os.makedirs(d, exist_ok=True)
        return os.path.join(d, f"{key}.json")
    def exists(self, entity, key):
        return os.path.exists(self.path(entity, key))
    def write(self, entity, key, record, source):
        p = self.path(entity, key)
        if os.path.exists(p):
            return False
        blob = json.dumps(record, ensure_ascii=False, sort_keys=True).encode()
        tmp = p + ".tmp"
        with open(tmp, "wb") as f: f.write(blob)
        os.chmod(tmp, 0o600); os.rename(tmp, p)
        man = os.path.join(os.path.dirname(p), "manifest.jsonl")
        entry = {"file": os.path.basename(p), "source": source, "bytes": len(blob),
                 "sha256": hashlib.sha256(blob).hexdigest(),
                 "fetched_at": datetime.now(timezone.utc).isoformat()}
        with open(man, "a") as f: f.write(json.dumps(entry) + "\n")
        self.counts[entity] = self.counts.get(entity, 0) + 1
        return True

def html_detail(client, sink, entity, key, path, extra=None):
    if sink.exists(entity, key): return None
    st, body = client.get(path)
    if st != 200:
        raise RuntimeError(f"GET {path} http {st}")
    html = body.decode("utf-8", "replace")
    fields, images = parse_form(html)
    rec = {"source": path, "fetched_at": datetime.now(timezone.utc).isoformat(),
           "html_sha256": hashlib.sha256(body).hexdigest(), "fields": fields, "images": images}
    if extra: rec.update(extra(html))
    sink.write(entity, key, rec, path)
    return rec

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--only", default="students,staff,roles,rewards,campaigns,courses,enrollments,sessions,rosters")
    ap.add_argument("--delay-ms", type=int, default=120)
    ap.add_argument("--limit", type=int, default=0, help="per-entity cap (spike testing)")
    args = ap.parse_args()
    env = load_env()
    base = env.get("OLD_SITE_BASE_URL", "").rstrip("/")
    user, pw = env.get("OLD_SITE_USERNAME", ""), env.get("OLD_SITE_PASSWORD", "")
    if not base or not user or not pw:
        raise SystemExit("OLD_SITE_* missing from .env / environment")
    client = Client(base, user, pw, args.delay_ms / 1000.0)
    sink = Sink("harvest-lake")
    only = set(s.strip() for s in args.only.split(","))
    lim = args.limit or None

    def take(rows): return rows[:lim] if lim else rows

    if "students" in only:
        for r in take(lake_rows("students")):
            guid = r["StudentGuid"]
            html_detail(client, sink, "students", guid, f"/admin/UserGroup/Edit/{guid}")
        print("students done", sink.counts.get("students", 0), flush=True)
    if "staff" in only:
        for r in take(lake_rows("staff")):
            guid = r["ADMIN_ID"]
            html_detail(client, sink, "staff", guid, f"/admin/Administrator/Edit/{guid}")
        print("staff done", sink.counts.get("staff", 0), flush=True)
    if "roles" in only:
        for r in take(lake_rows("roles")):
            rid = r["ID"]
            def role_extra(html, _rid=rid):
                perms = []
                for m in re.finditer(r'<input[^>]*name="ListPermission"[^>]*>', html):
                    tag = m.group(0)
                    v = re.search(r'value="(\d+)"', tag)
                    lab = re.search(r"<span>([^<]*)</span>", html[m.end():m.end()+200])
                    perms.append({"value": int(v.group(1)) if v else None,
                                  "checked": "checked" in tag,
                                  "label": lab.group(1).strip() if lab else ""})
                return {"permissions": perms}
            html_detail(client, sink, "roles", str(rid), f"/admin/RolePermission/Edit/{rid}", extra=role_extra)
        print("roles done", sink.counts.get("roles", 0), flush=True)
    if "rewards" in only:
        for r in take(lake_rows("rewards")):
            rid = r["RewardID"]
            html_detail(client, sink, "rewards", str(rid), f"/admin/Reward/Edit/{rid}")
        print("rewards done", sink.counts.get("rewards", 0), flush=True)
    if "campaigns" in only:
        for r in take(lake_rows("campaigns")):
            cid = r["ID"]
            html_detail(client, sink, "campaigns", str(cid), f"/admin/Campaign/Edit/{cid}")
        print("campaigns done", sink.counts.get("campaigns", 0), flush=True)
    if "courses" in only:
        for r in take(lake_rows("courses")):
            cid = r["ID"]
            def course_extra(html):
                out = {}
                m = re.search(r"TEACHER_ID\"\)\.data\('select2'\)\.trigger\('select',\s*\{\s*data:\s*\{\s*\"id\":\s*'([^']+)'", html)
                out["teacher_id_js"] = m.group(1) if m else None
                for var in ("enroll", "Attend", "other"):
                    m = re.search(r"var\s+" + var + r"\s*=\s*(\[.*?\]);", html, re.S)
                    vals = []
                    if m:
                        try: vals = json.loads(m.group(1))
                        except Exception: vals = [{"raw": m.group(1)[:500]}]
                    out[var] = vals
                return {"course_js": out}
            html_detail(client, sink, "courses", str(cid), f"/admin/Course/Edit/{cid}", extra=course_extra)
        print("courses done", sink.counts.get("courses", 0), flush=True)
    if "enrollments" in only:
        for r in take(lake_rows("courses")):
            cid = r["ID"]
            if sink.exists("enrollments", str(cid)): continue
            page = client.post_dt("/admin/api/SearchEnrollment", ["Name", "AdminName", "Date", ""], {"CouseID": str(cid), "UserID": ""})
            rec = {"source": f"POST /admin/api/SearchEnrollment CouseID={cid}", "course_id": cid,
                   "recordsTotal": page.get("recordsTotal"), "rows": page.get("data", [])}
            sink.write("enrollments", str(cid), rec, rec["source"])
        print("enrollments done", sink.counts.get("enrollments", 0), flush=True)
    session_rows = []
    if "sessions" in only or "rosters" in only:
        # Sessions derive from attendanceCourses (53) — the only courses with sessions.
        for r in take(lake_rows("attendanceCourses")):
            cid = r["ID"]
            if not sink.exists("sessions", str(cid)):
                page = client.post_dt("/admin/api/ClassAttendanceDetailSearch", ["dName", ""], {"CouseID": str(cid), "keyword": ""})
                rec = {"source": f"POST api/ClassAttendanceDetailSearch CouseID={cid}", "course_id": cid,
                       "recordsTotal": page.get("recordsTotal"), "rows": page.get("data", [])}
                sink.write("sessions", str(cid), rec, rec["source"])
            # collect ids from disk (fresh or resumed)
            try:
                saved = json.load(open(sink.path("sessions", str(cid))))
                for srow in saved.get("rows", []):
                    session_rows.append({**srow, "course_id": cid})
            except FileNotFoundError:
                pass
        print("sessions done; collected", len(session_rows), "sessions", flush=True)
    if "rosters" in only:
        for srow in take(session_rows):
            did = srow["dID"]
            if sink.exists("rosters", str(did)): continue
            page = client.post_dt("/admin/api/ClassAttendanceStudentCheckInSearch",
                                  ["StudentImg", "StudentName", "StudentNickName", "StudentSchool", "StudentCheckIn", "StudentPPoint", "StudentGivePoint"],
                                  {"CourseCampaignID": str(did), "keyword": ""})
            rec = {"source": f"POST api/ClassAttendanceStudentCheckInSearch CourseCampaignID={did}",
                   "course_id": srow["course_id"], "session": srow,
                   "recordsTotal": page.get("recordsTotal"), "rows": page.get("data", [])}
            sink.write("rosters", str(did), rec, rec["source"])
        print("rosters done", sink.counts.get("rosters", 0), flush=True)
    print("COUNTS", json.dumps(sink.counts, sort_keys=True))

if __name__ == "__main__":
    main()