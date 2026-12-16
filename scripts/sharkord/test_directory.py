from unittest import TestCase
import sqlite3
from unittest.mock import patch
from directory import reconcile, ISSUER


class Sync(TestCase):
    @patch('directory.Path.touch')
    def test_policy(self, touch):
        db = sqlite3.connect(':memory:')
        db.executescript("""CREATE TABLE roles(id,name,is_default);
            INSERT INTO roles VALUES(2,'Member',1);
            CREATE TABLE users(id INTEGER PRIMARY KEY,identity,password,password_set,name,
            oidc_issuer,oidc_sub,last_login_at,created_at,banned DEFAULT 0,ban_reason,
            banned_at,updated_at,token_version DEFAULT 0,avatar_id);
            CREATE TABLE user_roles(user_id,role_id,created_at);""")
        def sync(ids):
            return reconcile(db,dict(complete=True,members=[dict(sub=i*43,handle=i) for i in ids]),{})
        self.assertEqual(sync('abc')[1],3)
        db.execute("UPDATE users SET banned=1,ban_reason='manual' WHERE name='c'")
        db.execute("UPDATE users SET avatar_id=3 WHERE name='a'")
        db.execute("INSERT INTO user_roles VALUES(1,3,0)")
        db.commit()
        self.assertEqual(sync('a')[2],1)
        touch.assert_called_once()
        self.assertEqual(sync('abc')[3],1)
        self.assertEqual(sync('abc')[1:],(0,0,0,0))
        self.assertEqual(db.execute('SELECT banned,token_version,avatar_id FROM users ORDER BY id').fetchall(),[(0,0,3),(0,1,None),(1,0,None)])
        self.assertEqual(db.execute('SELECT role_id FROM user_roles ORDER BY role_id').fetchall(),[(2,),(2,),(2,),(3,)])
        with self.assertRaises(ValueError):
            sync('')
        with self.assertRaises(RuntimeError):
            sync('z')
