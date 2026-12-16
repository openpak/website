"""One reconciliation of the stock Sharkord 0.0.34 directory, run on the host."""
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import sqlite3
import subprocess
import time
import urllib.request
import uuid

ISSUER = 'https://openpak.org/sharkord'
ORIGIN = 'http://127.0.0.1:20010'
ROOT = Path('data/.config/sharkord')
MARK = 'OpenPak eligibility suspended'


def reconcile(db, snapshot, images):
    if snapshot.get('complete') is not True:
        raise ValueError('incomplete snapshot')
    rows = snapshot['members']
    members = {m['sub']: m['handle'] for m in rows}
    if not members or len(members) != len(rows) or any(
        not re.fullmatch('[a-zA-Z0-9_-]{43}', k) or not isinstance(v, str)
        or not v.strip() or len(v) > 64 for k, v in members.items()
    ):
        raise ValueError('invalid snapshot')
    now = int(time.time() * 1000)
    added = revoked = restored = imported = 0
    with db:
        db.execute('BEGIN IMMEDIATE')
        if db.execute('SELECT id,name FROM roles WHERE is_default=1').fetchall() != [(2,'Member')]:
            raise RuntimeError('unexpected default role')
        users = db.execute('SELECT id,oidc_sub,banned,ban_reason,avatar_id FROM users WHERE oidc_issuer=?', (ISSUER,)).fetchall()
        # A changed subject key must never replace a whole directory.
        if users and not any(u[1] in members for u in users):
            raise RuntimeError('unrecognized directory')
        for uid, sub, banned, reason, avatar in users:
            handle = members.pop(sub, None)
            if banned and reason != MARK:
                continue
            if handle is None:
                if not banned:
                    db.execute("""UPDATE users SET banned=1,ban_reason=?,banned_at=?,updated_at=?,
                        token_version=token_version+1,name='Unavailable member' WHERE id=?""", (MARK,now,now,uid))
                    revoked += 1
                continue
            if banned:
                db.execute('UPDATE users SET banned=0,ban_reason=NULL,banned_at=NULL WHERE id=?', (uid,))
                restored += 1
            db.execute('UPDATE users SET name=?,updated_at=? WHERE id=? AND name<>?', (handle,now,uid,handle))
            if avatar is None and sub in images:
                raw = images[sub]
                name = str(uuid.uuid4()) + '.png'
                (ROOT/'public'/name).write_bytes(raw)
                fid = db.execute("""INSERT INTO files(name,original_name,md5,user_id,size,mime_type,extension,created_at)
                    VALUES(?,?,?,?,?,'image/png','.png',?)""", (name,'avatar.png',hashlib.md5(raw).hexdigest(),uid,len(raw),now)).lastrowid
                db.execute('UPDATE users SET avatar_id=?,updated_at=? WHERE id=?', (fid,now,uid))
                imported += 1
        for sub, handle in members.items():
            if db.execute('SELECT 1 FROM users WHERE identity=? OR oidc_sub=?', (sub,sub)).fetchone():
                raise RuntimeError('conflicting binding')
            uid = db.execute("""INSERT INTO users(identity,password,password_set,name,oidc_issuer,oidc_sub,last_login_at,created_at)
                VALUES(?,?,0,?,?,?,0,?)""", (sub,secrets.token_hex(64),handle,ISSUER,sub,now)).lastrowid
            db.execute('INSERT INTO user_roles(user_id,role_id,created_at) VALUES(?,2,?)', (uid,now))
            added += 1
        if revoked:
            Path('runtime/revoke-sockets').touch()
    return len(rows), added, revoked, restored, imported


def main():
    key = os.environ['SHARKORD_DIRECTORY_KEY']
    request = urllib.request.Request(ORIGIN+'/internal/community/sharkord-directory',
        data=b'', headers={'Authorization':'Bearer '+key})
    with urllib.request.urlopen(request, timeout=70) as response:
        snapshot = json.load(response)
    db = sqlite3.connect('file:'+str(ROOT/'db.sqlite')+'?mode=rw', uri=True, timeout=10)
    db.execute('PRAGMA foreign_keys=ON')
    images = {}
    for sub, ticket in snapshot.get('pictures', {}).items():
        if not re.fullmatch('[a-zA-Z0-9_-]{16,256}', ticket):
            continue
        if not db.execute('SELECT 1 FROM users WHERE oidc_sub=? AND oidc_issuer=? AND banned=0 AND avatar_id IS NULL',(sub,ISSUER)).fetchone():
            continue
        try:
            with urllib.request.urlopen(ORIGIN+'/sharkord/oidc/avatar/'+ticket, timeout=5) as r:
                raw = r.read(307201)
            if len(raw)<=307200 and raw.startswith(b'\x89PNG\r\n\x1a\n'):
                images[sub] = raw
        except OSError:
            pass
    print('eligible added suspended restored avatars', *reconcile(db, snapshot, images))
    db.close()
    marker = Path('runtime/revoke-sockets')
    if marker.exists():
        subprocess.run(['systemctl','--user','try-restart','openpak-sharkord'], check=True)
        marker.unlink()


if __name__ == '__main__':
    main()
