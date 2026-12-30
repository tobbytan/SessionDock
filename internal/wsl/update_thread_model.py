import os, sys, glob, re, sqlite3, time, json

tid = sys.argv[1] if len(sys.argv) > 1 else ""
prov = sys.argv[2] if len(sys.argv) > 2 else ""
model = sys.argv[3] if len(sys.argv) > 3 else ""
effort = sys.argv[4] if len(sys.argv) > 4 else ""
if not tid or not prov:
    print("invalid arguments", file=sys.stderr)
    sys.exit(2)

home = os.environ.get("CODEX_HOME") or os.path.expanduser("~/.codex")
cands = []
for p in glob.glob(os.path.join(home, "state_*.sqlite")):
    m = re.search(r"state_(\d+)\.sqlite$", os.path.basename(p))
    if m:
        cands.append((int(m.group(1)), p))
if not cands:
    print("未找到 WSL Codex 状态数据库", file=sys.stderr)
    sys.exit(3)
db = max(cands)[1]

try:
    con = sqlite3.connect(db, timeout=10)
    bdir = os.environ.get("SM_BACKUP_DIR") or os.path.expanduser("~/.config/SessionDock/backups")
    if bdir:
        os.makedirs(bdir, exist_ok=True)
        bak = os.path.join(bdir, "wsl-codex-%s-%s.sqlite" % (os.path.basename(db), time.strftime("%Y%m%d-%H%M%S")))
        bcon = sqlite3.connect(bak)
        with bcon:
            con.backup(bcon)
        bcon.close()
except Exception as e:
    print("backup failed: %s" % e, file=sys.stderr)

row = con.execute("SELECT COALESCE(rollout_path,'') FROM threads WHERE id=?", (tid,)).fetchone()
if not row:
    print("会话不存在", file=sys.stderr)
    sys.exit(4)
rollout = row[0]
cols = [r[1] for r in con.execute("PRAGMA table_info(threads)")]
if effort and "reasoning_effort" in cols:
    cur = con.execute("UPDATE threads SET model_provider=?, model=?, reasoning_effort=? WHERE id=?", (prov, model, effort, tid))
else:
    cur = con.execute("UPDATE threads SET model_provider=?, model=?, reasoning_effort=COALESCE(reasoning_effort, NULL) WHERE id=?", (prov, model, tid))
if cur.rowcount != 1:
    print("更新失败", file=sys.stderr)
    sys.exit(5)
con.commit()
con.close()

if rollout and rollout.endswith(".jsonl") and os.path.exists(rollout):
    tmp = rollout + ".sm-tmp"
    try:
        with open(rollout, "r", encoding="utf-8", errors="surrogateescape") as f, open(tmp, "w", encoding="utf-8", errors="surrogateescape") as out:
            for line in f:
                eol = ""
                raw = line
                if line.endswith("\r\n"):
                    raw, eol = line[:-2], "\r\n"
                elif line.endswith("\n"):
                    raw, eol = line[:-1], "\n"
                if raw[:1] == "{" and ('"session_meta"' in raw or '"turn_context"' in raw):
                    try:
                        o = json.loads(raw)
                        p = o.get("payload") if isinstance(o, dict) else None
                        changed = False
                        if isinstance(p, dict):
                            t = o.get("type")
                            if t == "session_meta":
                                if prov:
                                    p["model_provider"] = prov
                                    changed = True
                            elif t == "turn_context":
                                if model:
                                    p["model"] = model
                                    changed = True
                                if effort and "reasoning_effort" in p:
                                    p["reasoning_effort"] = effort
                                    changed = True
                                cm = p.get("collaboration_mode")
                                if isinstance(cm, dict) and isinstance(cm.get("settings"), dict):
                                    s = cm["settings"]
                                    if model:
                                        s["model"] = model
                                        changed = True
                                    if effort and "reasoning_effort" in s:
                                        s["reasoning_effort"] = effort
                                        changed = True
                        if changed:
                            out.write(json.dumps(o, ensure_ascii=False, separators=(",", ":")) + eol)
                            continue
                    except Exception:
                        pass
                out.write(line)
        os.replace(tmp, rollout)
    except Exception as e:
        try:
            os.remove(tmp)
        except Exception:
            pass
        print("rollout 更新失败: %s" % e, file=sys.stderr)
        sys.exit(6)
