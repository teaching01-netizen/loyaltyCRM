#!/usr/bin/env python3
"""P2 transform: harvest lake -> staging CSVs + quarantine (plan section 7).

Pure stdlib, deterministic: same lake inputs -> byte-identical CSVs.
Reads harvest-lake/{lists,details,movements.xlsx}; writes
harvest-lake/derived/*.csv, quarantine.jsonl and manifest.json.
Re-runnable: outputs are rewritten wholesale each run (lake is immutable,
derived is disposable). Missing detail files quarantine as 'pending-*'
and clear on re-run after the detail harvest completes.
"""
import csv, glob, io, json, os, re, sys, zipfile
import xml.etree.ElementTree as ET
from collections import Counter, defaultdict
from datetime import datetime, timedelta, timezone

LAKE = "harvest-lake"
DERIVED = os.path.join(LAKE, "derived")
BKK = timezone(timedelta(hours=7))
ALL_PERMISSIONS = ["home","class_attendance","course","campaign","student",
                   "reward","redemption","point","role_permission","administrator"]
CAMPAIGN_TYPE = {1:"attendance",2:"enrollment",3:"normal",4:"specify_course"}
REDEMPTION_STATUS = {1:"awaiting",2:"rejected",3:"delivered",4:"cancelled"}

quarantine = []
notes = Counter()
def quar(entity, key, reason, detail=""):
    quarantine.append({"entity":entity,"source_key":str(key),"reason":reason,"detail":str(detail)[:300]})

# ---------- generic helpers ----------
def list_rows(name):
    rows=[]
    for f in sorted(glob.glob(os.path.join(LAKE,name,"page-*.json"))):
        rows += json.load(open(f))["data"]
    return rows

def detail_fields(entity, key):
    p=os.path.join(LAKE,"details",entity,f"{key}.json")
    if not os.path.exists(p): return None
    d=json.load(open(p))
    # case-insensitive field access: name -> [(value,checked),(...)]
    out={}
    for name,entries in (d.get("fields") or {}).items():
        out[name.lower()]=entries
    return {"raw":d,"fields":out}

def fval(det, name, default=""):
    if not det: return default
    es=det["fields"].get(name.lower())
    if not es: return default
    return es[0].get("value","") or default

def fchecked(det, name):
    if not det: return None
    es=det["fields"].get(name.lower()) or []
    for e in es:
        if e.get("checked"): return True
    return False if es else None

def fselected(det, name):
    """(value,text) of selected option in a select field, else None."""
    if not det: return None
    for e in det["fields"].get(name.lower(),[]):
        for o in e.get("options") or []:
            if o.get("selected"): return (o.get("value",""), (o.get("text") or "").strip())
    return None

def parse_dt(v):
    """ISO or dd/mm/yyyy[ hh:mm:ss] wall-clock Asia/Bangkok -> aware UTC datetime."""
    if v is None or v=="": return None
    if isinstance(v,(int,float)): return None
    s=str(v).strip()
    fmts=["%Y-%m-%dT%H:%M:%S.%f","%Y-%m-%dT%H:%M:%S","%Y-%m-%d",
          "%d/%m/%Y %H:%M:%S","%d/%m/%Y %H:%M","%d/%m/%Y","%d/%m/%Y %H:%M:%S.%f"]
    # ISO with Z/offset
    try:
        d=datetime.fromisoformat(s.replace("Z","+00:00"))
        if d.tzinfo is None: d=d.replace(tzinfo=BKK)
        return d.astimezone(timezone.utc)
    except ValueError:
        pass
    for f in fmts:
        try:
            return datetime.strptime(s,f).replace(tzinfo=BKK).astimezone(timezone.utc)
        except ValueError:
            continue
    return None

def parse_date_only(v):
    d=parse_dt(v)
    return d.date().isoformat() if d else None

def fmt_dt(d):
    if d is None: return ""
    return d.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")

def cs_bool(v):
    if isinstance(v,bool): return v
    return str(v).strip().lower() in ("true","1","yes")

def digits(v): return re.sub(r"\D","",v or "")

def phone_or_none(raw, entity, key, field):
    d=digits(raw)
    if d=="": return ""
    if re.fullmatch(r"\d{10}",d): return d
    quar(entity,key,f"phone-format:{field}",raw)
    return ""

def to_int(v, default=None):
    try:
        if v is None or v=="": return default
        return int(float(v))
    except Exception:
        return default

# ---------- load lake ----------
students_l=list_rows("students"); courses_l=list_rows("courses"); campaigns_l=list_rows("campaigns")
balances_l=list_rows("balances"); rewards_l=list_rows("rewards"); redemptions_l=list_rows("redemptions")
staff_l=list_rows("staff"); roles_l=list_rows("roles"); att_l=list_rows("attendanceCourses")

stu_by_guid={r["StudentGuid"]:r for r in students_l}
stu_guid_by_wcode={r["StudentID"]:r["StudentGuid"] for r in students_l}
staff_by_guid={r["ADMIN_ID"]:r for r in staff_l}
staff_guid_by_email={str(r["EMAIL"]).lower():r["ADMIN_ID"] for r in staff_l}
camp_by_id={r["ID"]:r for r in campaigns_l}
camp_by_name=defaultdict(list)
for r in campaigns_l: camp_by_name[r["Name"]].append(r)
course_by_id={r["ID"]:r for r in courses_l}
course_by_name=defaultdict(list)
for r in courses_l: course_by_name[r["Name"]].append(r)
role_name_by_id={r["ID"]:r["ROLE_NAME"] for r in roles_l}
role_id_by_name={r["ROLE_NAME"]:r["ID"] for r in roles_l}

# staff full names from details (for enrolled_by / name resolution)
staff_name_by_guid={}
for r in staff_l:
    det=detail_fields("staff",r["ADMIN_ID"])
    if det: staff_name_by_guid[r["ADMIN_ID"]]=fval(det,"FULL_NAME")
staff_guid_by_name=defaultdict(list)
for g,n in staff_name_by_guid.items():
    if n: staff_guid_by_name[n].append(g)

os.makedirs(DERIVED,exist_ok=True)
writers={}
def writer(name, fieldnames):
    fh=open(os.path.join(DERIVED,name+".csv"),"w",newline="",encoding="utf-8")
    w=csv.DictWriter(fh,fieldnames=fieldnames)
    w.writeheader()
    writers[name]=(fh,w)
    return w
def close_all():
    for fh,_ in writers.values(): fh.close()

COUNTS=Counter()
def emit(name,row):
    writers[name][1].writerow(row); COUNTS[name]+=1

# ---------- 7.1 roles ----------
writer("roles",["id","name","permissions","created_at","updated_at","created_by_email","updated_by_email"])
for r in roles_l:
    det=detail_fields("roles",r["ID"])
    perms=[]
    if det and det["raw"].get("permissions") is not None:
        for p in sorted(det["raw"]["permissions"],key=lambda x:x["value"] or 0):
            if p.get("checked") and 1 <= (p.get("value") or 0) <= 10:
                perms.append(ALL_PERMISSIONS[p["value"]-1])
    else:
        quar("roles",r["ID"],"pending-detail")
        continue
    emit("roles",{"id":r["ID"],"name":r["ROLE_NAME"],
                  "permissions":"{"+",".join(perms)+"}",
                  "created_at":fmt_dt(parse_dt(r.get("CREATE_DATE"))),
                  "updated_at":fmt_dt(parse_dt(r.get("UPDATE_DATE"))),
                  "created_by_email":r.get("CREATE_BY") or "","updated_by_email":r.get("UPDATE_BY") or ""})

# ---------- 7.2 staff ----------
writer("users",["id","email","full_name","password_hash","role_id","is_active","created_at","created_by","updated_at","updated_by"])
for r in staff_l:
    guid=r["ADMIN_ID"]
    det=detail_fields("staff",guid)
    if not det:
        quar("users",guid,"pending-detail"); continue
    full=fval(det,"FULL_NAME")
    if not full:
        quar("users",guid,"missing-full-name"); continue
    sel=fselected(det,"RoleID") or fselected(det,"ROLE_ID")
    role_id=(to_int(sel[0]) if sel else None) or to_int(fval(det,"ROLE_ID")) or role_id_by_name.get(r.get("ROLE_NAME"))
    active=fchecked(det,"IS_ACTIVE")
    if active is None:
        active=True; notes["staff_active_assumed_true"]+=1
    emit("users",{"id":guid,"email":str(r["EMAIL"]).lower(),"full_name":full,
                  "password_hash":"","role_id":role_id,"is_active":str(active).lower(),
                  "created_at":fmt_dt(parse_dt(r.get("CREATE_DATE"))),
                  "created_by":staff_guid_by_email.get(str(r.get("CREATE_BY") or "").lower(),""),
                  "updated_at":fmt_dt(parse_dt(r.get("UPDATE_DATE"))),
                  "updated_by":staff_guid_by_email.get(str(r.get("UPDATE_BY") or "").lower(),"")})

# ---------- 7.4 campaigns (before courses/ledger resolution) ----------
writer("campaigns",["id","code","name","kind","points","limit_per_student","is_active","created_at","created_by","updated_at","updated_by"])
for r in campaigns_l:
    det=detail_fields("campaigns",r["ID"])
    if det:
        pts=to_int(fval(det,"POINT"), r.get("Point"))
        lim_raw=fval(det,"LIMIT")
        lim=to_int(lim_raw, r.get("Limit")) if lim_raw!="" else r.get("Limit")
        act=fchecked(det,"IS_ACTIVE")
        is_active=(act if act is not None else bool(r.get("Active")))
        created_by=fval(det,"CREATE_BY"); updated_by=fval(det,"UPDATE_BY")
        created_at=fmt_dt(parse_dt(fval(det,"CREATE_DATE"))) or fmt_dt(parse_dt(r.get("CREATE_DATE")))
        updated_at=fmt_dt(parse_dt(fval(det,"UPDATE_DATE"))) or fmt_dt(parse_dt(r.get("UPDATE_DATE")))
        code=fval(det,"CAMPAIGN_CODE") or r.get("Code") or ""
        name=fval(det,"CAMPAIGN_NAME") or r.get("Name")
    else:
        pts=r.get("Point"); lim=r.get("Limit"); is_active=bool(r.get("Active"))
        created_by=""; updated_by=""; created_at=""; updated_at=""; code=r.get("Code") or ""; name=r.get("Name")
    kind=CAMPAIGN_TYPE.get(r.get("Type"))
    if pts is None or pts<=0:
        quar("campaigns",r["ID"],"points-not-positive",f"Point={pts}"); continue
    if kind is None:
        quar("campaigns",r["ID"],"unknown-campaign-type",f"Type={r.get('Type')}"); continue
    emit("campaigns",{"id":r["ID"],"code":code,"name":name,"kind":kind,"points":pts,
                      "limit_per_student":"" if lim is None else lim,"is_active":str(is_active).lower(),
                      "created_at":created_at,"created_by":created_by if created_by in staff_by_guid else "",
                      "updated_at":updated_at,"updated_by":updated_by if updated_by in staff_by_guid else ""})

# ---------- 7.3 students ----------
writer("students",["id","wcode","first_name_en","last_name_en","nickname","school","phone","parent_phone","avatar_url","image_file_id","is_active","terminated_at","expires_at","created_at"])
for r in students_l:
    guid=r["StudentGuid"]
    det=detail_fields("students",guid)
    if not det:
        quar("students",guid,"pending-detail"); continue
    wcode=fval(det,"STUDENT_ID") or r.get("StudentID") or ""
    if not re.fullmatch(r"W\d{6}",wcode or ""):
        quar("students",guid,"bad-wcode",wcode); continue
    first=fval(det,"FIRST_NAME_EN"); last=fval(det,"LAST_NAME_EN")
    if not first or not last:
        quar("students",guid,"missing-name-parts",f"first={first!r} last={last!r}"); continue
    img_id=fval(det,"IMAGE_FILE_ID")
    emit("students",{"id":guid,"wcode":wcode,"first_name_en":first,"last_name_en":last,
                     "nickname":fval(det,"NICK_NAME"),"school":fval(det,"SCHOOL_NAME") or (r.get("School") if isinstance(r.get("School"),str) else ""),
                     "phone":phone_or_none(fval(det,"PHONE") or r.get("MobilePhone"),"students",guid,"phone"),
                     "parent_phone":phone_or_none(fval(det,"PARENT_PHONE") or r.get("ParentPhone"),"students",guid,"parent_phone"),
                     "avatar_url":"","image_file_id":img_id,
                     "is_active":str(bool(r.get("IsActive"))).lower(),
                     "terminated_at":"","expires_at":fmt_dt(parse_dt(r.get("ExpireDate"))),
                     "created_at":fmt_dt(parse_dt(fval(det,"CREATE_DATE")))})

# ---------- 7.5 courses + links ----------
writer("courses",["id","name","detail","image_url","image_file_id","teacher_id","starts_on","ends_on","is_active","limit_participation_points","created_at","created_by","updated_at","updated_by"])
writer("course_campaigns",["course_id","campaign_id","purpose"])
for r in courses_l:
    cid=r["ID"]
    det=detail_fields("courses",cid)
    if not det:
        quar("courses",cid,"pending-detail"); continue
    js=det["raw"].get("course_js") or {}
    teacher=js.get("teacher_id_js") or ""
    if teacher and teacher not in staff_by_guid:
        quar("courses",cid,"teacher-unresolved",teacher); teacher=""
    is_del=cs_bool(fval(det,"IS_DELETE"))
    status_checked=None
    for e in det["fields"].get("status",[]):
        if e.get("checked"): status_checked=e.get("value","")
    status_active = (status_checked in ("1","Active","ACTIVE")) if status_checked is not None else (r.get("StatusInt")==1)
    is_active = status_active and not is_del
    starts=parse_date_only(r.get("Start")) or parse_date_only(fval(det,"START_DATE"))
    ends=parse_date_only(r.get("End")) or parse_date_only(fval(det,"END_DATE"))
    if not starts or not ends:
        quar("courses",cid,"missing-dates",f"start={r.get('Start')} end={r.get('End')}"); continue
    if ends < starts:
        quar("courses",cid,"end-before-start",f"{starts}..{ends}"); continue
    lim=to_int(fval(det,"LIMIT_POINTS_PARTICIPATION"))
    emit("courses",{"id":cid,"name":fval(det,"COURSE_NAME") or r.get("Name"),"detail":fval(det,"COURSE_DETAIL"),
                    "image_url":"","image_file_id":fval(det,"IMAGE_ID"),"teacher_id":teacher,
                    "starts_on":starts,"ends_on":ends,"is_active":str(is_active).lower(),
                    "limit_participation_points":"" if lim is None else lim,
                    "created_at":fmt_dt(parse_dt(fval(det,"CREATE_DATE"))),
                    "created_by":fval(det,"CREATE_BY") if fval(det,"CREATE_BY") in staff_by_guid else "",
                    "updated_at":fmt_dt(parse_dt(fval(det,"UPDATE_DATE"))),
                    "updated_by":fval(det,"UPDATE_BY") if fval(det,"UPDATE_BY") in staff_by_guid else ""})
    seen=set()
    for purpose,key in [("enrollment","enroll"),("attendance","Attend"),("other","other")]:
        for item in js.get(key) or []:
            camp_id=to_int(item.get("id"))
            if camp_id is None: continue
            tup=(cid,camp_id,purpose)
            if tup in seen: continue
            seen.add(tup)
            if camp_id not in camp_by_id:
                quar("course_campaigns",cid,"campaign-missing",f"{purpose}:{camp_id}"); continue
            emit("course_campaigns",{"course_id":cid,"campaign_id":camp_id,"purpose":purpose})

# ---------- 7.8 rewards ----------
writer("rewards",["id","name","description","image_url","image_file_id","points","starts_on","ends_on","is_active","ordering","created_at"])
for r in rewards_l:
    det=detail_fields("rewards",r["RewardID"])
    name=(fval(det,"REWARD_NAME") if det else "") or r.get("RewardName") or ""
    pts=to_int(fval(det,"POINT_REDEEM") if det else "", r.get("PointRedeem"))
    if pts is None or pts<=0:
        quar("rewards",r["RewardID"],"points-not-positive",f"PointRedeem={r.get('PointRedeem')}"); continue
    starts=parse_date_only(r.get("StartDate")) or (parse_date_only(fval(det,"START_DATE")) if det else None)
    ends=parse_date_only(r.get("EndDate")) or (parse_date_only(fval(det,"END_DATE")) if det else None)
    if not starts or not ends:
        quar("rewards",r["RewardID"],"missing-dates",f"{r.get('StartDate')}..{r.get('EndDate')}"); continue
    act=fchecked(det,"IS_ACTIVE") if det else None
    if act is None:
        sv=r.get("Status"); act = sv if isinstance(sv,bool) else str(sv).lower() in ("active","1","true")
    emit("rewards",{"id":r["RewardID"],"name":name,"description":fval(det,"DESCRIPTION") if det else "",
                    "image_url":"","image_file_id":fval(det,"IMAGE_FILE_ID") if det else (r.get("RewardImage") or ""),
                    "points":pts,"starts_on":starts,"ends_on":ends,"is_active":str(bool(act)).lower(),
                    "ordering":to_int(fval(det,"ORDERING") if det else "", r.get("Ordering")) or 0,
                    "created_at":""})

# ---------- 7.8 redemptions ----------
writer("redemptions",["id","student_id","reward_id","points","status","reason","created_at","resolved_at","resolved_by"])
valid_reward_ids={r["RewardID"] for r in rewards_l}
for r in redemptions_l:
    guid=r.get("UserID") if re.fullmatch(r"[0-9a-f-]{36}",r.get("UserID") or "") else stu_guid_by_wcode.get(r.get("StudentID") or "")
    if not guid:
        quar("redemptions",r["RedemptionID"],"student-unresolved",r.get("StudentID")); continue
    if r.get("RewardID") not in valid_reward_ids:
        quar("redemptions",r["RedemptionID"],"reward-unresolved",r.get("RewardID")); continue
    st=REDEMPTION_STATUS.get(r.get("Status"))
    if not st:
        quar("redemptions",r["RedemptionID"],"unknown-status",r.get("Status")); continue
    created=parse_dt(r.get("RedemptionDate"))
    emit("redemptions",{"id":r["RedemptionID"],"student_id":guid,"reward_id":r["RewardID"],
                        "points":r.get("RedemptionPoint"),"status":st,"reason":r.get("Reason") or "",
                        "created_at":fmt_dt(created),
                        "resolved_at":fmt_dt(created) if st!="awaiting" else "","resolved_by":""})

# ---------- enrollments ----------
writer("enrollments", ["course_id", "student_id", "enrolled_at", "enrolled_by"])
_enroll_best = {}
for _f in sorted(glob.glob(os.path.join(LAKE, "details", "enrollments", "*.json"))):
    _d = json.load(open(_f))
    _cid = _d.get("course_id")
    if _cid is None:
        try:
            _cid = int(os.path.basename(_f)[:-5])
        except Exception:
            continue
    for _row in _d.get("rows", []):
        _m = re.match(r"(W\d{6})\s*-", _row.get("Name") or "")
        if not _m:
            quar("enrollments", _cid, "wcode-parse", _row.get("Name"))
            continue
        _guid = stu_guid_by_wcode.get(_m.group(1))
        if not _guid:
            quar("enrollments", _cid, "student-unresolved", _m.group(1))
            continue
        _by = staff_guid_by_name.get(_row.get("AdminName") or [])
        _enrolled_by = _by[0] if _by and len(_by) == 1 else ""
        if not _enrolled_by:
            notes["enrollment_by_unresolved"] += 1
        _dt = parse_dt(_row.get("Date"))
        _key = (_cid, _guid)
        if _key in _enroll_best:
            notes["enrollments_deduped"] += 1
            if _dt and (_enroll_best[_key][0] is None or _dt < _enroll_best[_key][0]):
                _enroll_best[_key] = (_dt, _enrolled_by)
        else:
            _enroll_best[_key] = (_dt, _enrolled_by)
for (_cid, _guid), (_dt, _enrolled_by) in sorted(_enroll_best.items()):
    emit("enrollments", {"course_id": _cid, "student_id": _guid,
                          "enrolled_at": fmt_dt(_dt), "enrolled_by": _enrolled_by})
# ---------- movements (xlsx) ----------
def load_movements():
    path=os.path.join(LAKE,"movements","movements.xlsx")
    z=zipfile.ZipFile(path)
    ns={"m":"http://schemas.openxmlformats.org/spreadsheetml/2006/main"}
    ss=[]
    root=ET.fromstring(z.read("xl/sharedStrings.xml"))
    for si in root.findall("m:si",ns):
        ss.append("".join(t.text or "" for t in si.iter("{%s}t"%ns["m"])))
    sheet=ET.fromstring(z.read("xl/worksheets/sheet1.xml"))
    hdr=['Date','StudentID','Fullname','Nickname','Campaign','Course','Description','Points','Adjusted']
    rows=[]
    for row in sheet.findall(".//m:row",ns)[1:]:
        cells=row.findall("m:c",ns)
        vals={}
        for i,c in enumerate(cells[:9]):
            v=c.find("m:v",ns); val=v.text if v is not None else None
            if c.get("t")=="s" and val is not None: val=ss[int(val)]
            vals[hdr[i]]=val
        try: serial=float(vals['Date'])
        except Exception: serial=None
        vals['_dt']= (datetime(1899,12,30)+timedelta(days=serial)).replace(tzinfo=BKK).astimezone(timezone.utc) if serial else None
        vals['_points']=to_int(vals['Points'],0)
        rows.append(vals)
    return rows

movements=load_movements()

# ---------- sessions + rosters (as available) ----------
sessions_by_course={}
for f in sorted(glob.glob(os.path.join(LAKE,"details","sessions","*.json"))):
    d=json.load(open(f))
    sessions_by_course[d["course_id"]]=d.get("rows",[])
roster_by_session={}
for f in sorted(glob.glob(os.path.join(LAKE,"details","rosters","*.json"))):
    d=json.load(open(f))
    sid=d["session"]["dID"]
    roster_by_session[sid]={"course_id":d["course_id"],"session":d["session"],"rows":d.get("rows",[])}
sessions_index={}  # dID -> (course_id,row)
for cid,rows in sessions_by_course.items():
    for srow in rows: sessions_index[srow["dID"]]=(cid,srow)

def seq_of(dname, fallback):
    m=re.search(r"(\d+)\s*$",dname or "")
    return int(m.group(1)) if m else fallback

# ---------- ledger classification (7.7, OD1 gross-balance) ----------
writer("points_ledger",["student_id","points","origin","campaign_id","course_id","session_id","reward_id","redemption_id","description","campaign_limit","actor_id","created_at"])
camp_created = {}
for _r in campaigns_l:
    _det = detail_fields("campaigns", _r["ID"])
    if _det:
        _cd = parse_dt(fval(_det, "CREATE_DATE"))
        if _cd:
            camp_created[_r["ID"]] = _cd

# --- synthetic campaigns from movement evidence (plan 7.4/11.1) ---
_mov_camp_stats = {}
for _mv in movements:
    _nm = _mv.get("Campaign") or ""
    if _nm in ("", "-") or _nm in camp_by_name:
        continue
    _st = _mov_camp_stats.setdefault(_nm, {"n": 0, "amounts": Counter(), "min_dt": None})
    _st["n"] += 1
    _st["amounts"][_mv["_points"]] += 1
    if _mv["_dt"] and (_st["min_dt"] is None or _mv["_dt"] < _st["min_dt"]):
        _st["min_dt"] = _mv["_dt"]
_next_camp_id = (max(camp_by_id) + 1) if camp_by_id else 1
for _nm, _st in sorted(_mov_camp_stats.items()):
    if _st["n"] < 100:
        continue
    _mode = _st["amounts"].most_common(1)[0][0] if _st["amounts"] else 1
    if _mode <= 0:
        _mode = 1
    emit("campaigns", {"id": _next_camp_id, "code": "", "name": _nm, "kind": "normal",
                       "points": _mode, "limit_per_student": "", "is_active": "false",
                       "created_at": fmt_dt(_st["min_dt"]), "created_by": "",
                       "updated_at": "", "updated_by": ""})
    _synth = {"ID": _next_camp_id, "Code": None, "Name": _nm, "Type": 3,
              "TypeName": "Normal", "Point": _mode, "Limit": None, "Active": False}
    camp_by_id[_next_camp_id] = _synth
    camp_by_name[_nm].append(_synth)
    notes[f"synthetic_campaign_rows:{_nm}"] += _st["n"]
    _next_camp_id += 1

enroll_by_student = defaultdict(set)
for _f in glob.glob(os.path.join(LAKE, "details", "enrollments", "*.json")):
    _d = json.load(open(_f))
    _cid = _d.get("course_id")
    if _cid is None:
        try: _cid = int(os.path.basename(_f)[:-5])
        except Exception: continue
    for _row in _d.get("rows", []):
        _m = re.match(r"(W\d{6})\s*-", _row.get("Name") or "")
        if _m and _m.group(1) in stu_guid_by_wcode:
            enroll_by_student[stu_guid_by_wcode[_m.group(1)]].add(_cid)

course_link_camps = defaultdict(dict)
for _cid in course_by_id:
    _det = detail_fields("courses", _cid)
    if not _det:
        continue
    _js = _det["raw"].get("course_js") or {}
    for _purpose, _key in [("enrollment", "enroll"), ("attendance", "Attend"), ("other", "other")]:
        for _item in _js.get(_key) or []:
            _camp = to_int(_item.get("id"))
            if _camp:
                course_link_camps[_cid][_camp] = _purpose

valid_camp_ids = set(camp_by_id)
ledger_rows_meta = []
_limit1_seen = set()  # (student_guid, campaign_id) for limit-1 campaign rows

def resolve_campaign_by_name(name, points_hint=None, when_dt=None):
    cands = camp_by_name.get(name) or []
    if len(cands) == 1:
        return cands[0]
    if len(cands) > 1 and points_hint is not None:
        f = [c for c in cands if c.get("Point") == points_hint]
        if len(f) == 1:
            return f[0]
    if len(cands) > 1 and when_dt is not None and camp_created:
        dated = [c for c in cands if c["ID"] in camp_created]
        if dated:
            eligible = [c for c in dated if camp_created[c["ID"]] <= when_dt]
            pool = eligible or dated
            return max(pool, key=lambda c: camp_created[c["ID"]]) if eligible else min(pool, key=lambda c: camp_created[c["ID"]])
    return None

def resolve_class_session(mv, guid):
    cand = []
    for c in course_by_name.get(mv.get("Course") or "") or []:
        for srow in sessions_by_course.get(c["ID"], []):
            if srow.get("dName") != mv.get("Campaign"):
                continue
            rost = roster_by_session.get(srow["dID"])
            if rost and any(x.get("StudentID") == guid for x in rost["rows"]):
                cand.append((c, srow))
    if len(cand) == 1:
        return cand[0][1], cand[0][0]["ID"]
    return None, None

def resolve_course_campaign(mv, guid):
    pairs = []
    for c in course_by_name.get(mv.get("Course") or "") or []:
        for camp_id in course_link_camps.get(c["ID"], {}):
            crow = camp_by_id.get(camp_id)
            if crow and crow["Name"] == (mv.get("Campaign") or ""):
                pairs.append((c["ID"], crow))
    if not pairs:
        rc = resolve_campaign_by_name(mv.get("Campaign") or "", mv["_points"], mv["_dt"])
        if not rc:
            return None, None
        cs = course_by_name.get(mv.get("Course") or "") or []
        if len(cs) == 1:
            return cs[0]["ID"], rc
        enrolled = [c for c in cs if c["ID"] in enroll_by_student.get(guid, set())]
        if len(enrolled) == 1:
            return enrolled[0]["ID"], rc
        return None, None
    if len(pairs) == 1:
        return pairs[0]
    enrolled = [p for p in pairs if p[0] in enroll_by_student.get(guid, set())]
    if len(enrolled) == 1:
        return enrolled[0]
    return None, None

_ledger_out = []
for mv in movements:
    wcode = mv.get("StudentID") or ""
    guid = stu_guid_by_wcode.get(wcode)
    if not guid:
        quar("points_ledger", wcode, "student-unresolved", mv.get("Campaign"))
        continue
    pts = mv["_points"]
    if pts == 0:
        quar("points_ledger", wcode, "zero-points", f"{mv.get('Campaign')}|{mv.get('Course')}")
        continue
    created = mv["_dt"]
    campaign_name = mv.get("Campaign") or ""
    course_name = mv.get("Course") or "-"
    row = {"student_id": guid, "points": pts, "campaign_id": "", "course_id": "",
           "session_id": "", "reward_id": "", "redemption_id": "",
           "description": mv.get("Description") or "", "campaign_limit": "",
           "actor_id": "", "created_at": fmt_dt(created)}
    if mv.get("Adjusted") == "Yes" or pts < 0:
        row["origin"] = "adjustment"
        if course_name not in ("-", ""):
            cc = course_by_name.get(course_name) or []
            if len(cc) == 1:
                row["course_id"] = cc[0]["ID"]
        if campaign_name not in ("-", ""):
            rc = resolve_campaign_by_name(campaign_name, pts, created)
            if rc:
                row["campaign_id"] = rc["ID"]
        _ledger_out.append(row)
        continue
    if course_name not in ("-", ""):
        srow, cid = resolve_class_session(mv, guid) if sessions_by_course else (None, None)
        if srow and srow.get("dCampaingID") in valid_camp_ids:
            row["origin"] = "class"
            row["course_id"] = cid
            row["session_id"] = srow["dID"]
            row["campaign_id"] = srow.get("dCampaingID")
            _ledger_out.append(row)
            ledger_rows_meta.append((guid, srow["dID"], created))
            continue
        cid2, crow = resolve_course_campaign(mv, guid)
        if crow:
            # No session record exists for this award. The attendance
            # templates are shared across courses with Limit=1, so loading
            # as origin=campaign would collide on the limit-1 unique index
            # (13,567 extra rows measured). Adjustment carries the
            # campaign+course context truthfully without that constraint.
            row["origin"] = "adjustment"
            row["course_id"] = cid2
            row["campaign_id"] = crow["ID"]
            notes["class_to_adjustment_fallback"] += 1
            _ledger_out.append(row)
            continue
        quar("points_ledger", wcode, "class-unresolved", f"{course_name}|{campaign_name}|pts={pts}")
        continue
    rc = resolve_campaign_by_name(campaign_name, pts, created)
    if not rc:
        quar("points_ledger", wcode, "campaign-unresolved", campaign_name)
        continue
    if rc.get("Limit") == 1:
        _k = (guid, rc["ID"])
        if _k in _limit1_seen:
            quar("points_ledger", wcode, "campaign-limit-duplicate", campaign_name)
            continue
        _limit1_seen.add(_k)
    row["origin"] = "campaign"
    row["campaign_id"] = rc["ID"]
    row["campaign_limit"] = "" if rc.get("Limit") is None else rc.get("Limit")
    _ledger_out.append(row)
# Balance>=0 guard (mig 0002 check constraint): a student's loaded ledger
# must not sum negative. Source data has exactly one such student (sum -1:
# a 1-point overdraft). Quarantine that student's most-negative adjustment
# rows (deterministic order) until the sum is >= 0; counted in notes.
_sums = defaultdict(int)
for _r in _ledger_out:
    _sums[_r["student_id"]] += _r["points"]
for _sid, _sum in list(_sums.items()):
    if _sum >= 0:
        continue
    _negs = sorted(
        [r for r in _ledger_out if r["student_id"] == _sid and r["origin"] == "adjustment" and r["points"] < 0],
        key=lambda r: r["points"])
    _drop = set()
    for _r in _negs:
        if _sum >= 0:
            break
        _drop.add(id(_r))
        _sum -= _r["points"]
        notes["negative_balance_adjustments_quarantined"] += 1
        quar("points_ledger", _sid, "negative-balance-adjustment", f"pts={_r['points']}")
    _ledger_out = [r for r in _ledger_out if id(r) not in _drop]
for _r in _ledger_out:
    emit("points_ledger", _r)
# ---------- sessions final (derived dates/status, 7.6) ----------
writer("attendance_sessions",["id","course_id","campaign_id","seq","name","starts_at","ends_at","status"])
session_dates={}
for guid,sid,dt in ledger_rows_meta:
    if dt is None: continue
    cur=session_dates.setdefault(sid,[])
    cur.append(dt)
for cid,rows in sessions_by_course.items():
    for idx,srow in enumerate(rows):
        sid=srow["dID"]
        camp_id=srow.get("dCampaingID")
        if camp_id not in valid_camp_ids:
            quar("attendance_sessions",sid,"campaign-missing",f"course={cid} camp={camp_id}"); continue
        rost=roster_by_session.get(sid,{"rows":[]})
        any_checkin=any(r.get("StudentCheckIn") for r in rost["rows"])
        dates=session_dates.get(sid) or []
        status="closed" if ((srow.get("dStatus") or "")=="Finished" or any_checkin or dates) else "scheduled"
        emit("attendance_sessions",{"id":sid,"course_id":cid,"campaign_id":camp_id,
            "seq":seq_of(srow.get("dName"),idx+1),"name":srow.get("dName") or "",
            "starts_at":fmt_dt(min(dates)) if dates else "","ends_at":fmt_dt(max(dates)) if dates else "",
            "status":status})

# ---------- checkins (7.6) ----------
writer("checkins",["session_id","student_id","checked_in_at","source","qr_rotation","actor_id","note"])
ledger_date_by_student_session={}
for guid,sid,dt in ledger_rows_meta:
    if dt: ledger_date_by_student_session[(sid,guid)]=dt
for sid,rost in roster_by_session.items():
    cid=rost["course_id"]
    course=course_by_id.get(cid)
    for rrow in rost["rows"]:
        if not rrow.get("StudentCheckIn"): continue
        guid=rrow.get("StudentID")
        if guid not in stu_by_guid:
            quar("checkins",sid,"student-unresolved",guid); continue
        dt=ledger_date_by_student_session.get((sid,guid))
        if dt is None and session_dates.get(sid): dt=min(session_dates[sid])
        if dt is None and course:
            d0=parse_dt(course.get("Start"))
            dt=d0
        emit("checkins",{"session_id":sid,"student_id":guid,"checked_in_at":fmt_dt(dt),
                         "source":"import","qr_rotation":"","actor_id":"","note":""})

# ---------- expected balances (gate evidence) ----------
writer("expected_balances",["student_id","wcode","old_current_point","sum_movements"])
mov_by_wcode=defaultdict(int)
for mv in movements: mov_by_wcode[mv.get("StudentID") or ""]+=mv["_points"]
for b in balances_l:
    emit("expected_balances",{"student_id":b.get("UserID") or stu_guid_by_wcode.get(b.get("StudentID") or "",""),
        "wcode":b.get("StudentID"),"old_current_point":b.get("CurrentPoint"),
        "sum_movements":mov_by_wcode.get(b.get("StudentID") or "",0)})

close_all()

# quarantine + manifest
with open(os.path.join(DERIVED,"quarantine.jsonl"),"w") as f:
    for q in quarantine: f.write(json.dumps(q,ensure_ascii=False)+"\n")
qcounts=Counter(q["entity"]+":"+q["reason"] for q in quarantine)
manifest={"generated_at":datetime.now(timezone.utc).isoformat(),
          "counts":{k:COUNTS.get(k,0) for k in sorted(COUNTS)},
          "quarantine_total":len(quarantine),
          "quarantine_by":dict(sorted(qcounts.items())),
          "notes":dict(notes)}
with open(os.path.join(DERIVED,"manifest.json"),"w") as f: json.dump(manifest,f,indent=1,sort_keys=True)
print(json.dumps(manifest,indent=1,sort_keys=True)[:3000])