# SPDX-License-Identifier: AGPL-3.0-or-later
"""Apply to the published OpenPak avatar overlay, never to a different API version."""

from pathlib import Path
import sys
import hashlib

raw = Path(sys.argv[1]).read_bytes()
if (
    hashlib.sha256(raw).hexdigest()
    != "aa31c16f547f09123fa326327d91693c12cebc4267bf200854476019b853f764"
):
    raise SystemExit("unexpected avatar API build")
s = raw.decode()
a = s.index(
    "  async sendFriendRequest({\n    userId,\n    targetId,\n    staffForceAccept,"
)
b = s.index("  async blockUser({", a)
t = (
    s[a:b]
    .replace("    staffForceAccept,", "    fromSnapshot = false, staffForceAccept,", 1)
    .replace(
        "    targetRequestConfirmed = false",
        "    fromSnapshot = false,targetRequestConfirmed = false",
        1,
    )
)
t = t.replace(
    "    const requestRelationship = await this.createFriendRequest",
    '    if(!fromSnapshot) await opChange(userId,targetId,"request");\n    const requestRelationship = await this.createFriendRequest',
)
t = t.replace(
    "    const [userRelationship, targetRelationship] = await this.upsertMutualFriendship",
    '    if(!fromSnapshot) await opChange(userId,targetId,"accept");\n    const [userRelationship, targetRelationship] = await this.upsertMutualFriendship',
)
assert t.count("opChange(") == 2
pending = "    if (pendingRequestFromTarget) {"
assert t.count(pending) == 1
t = t.replace(
    pending, pending + '\n      if(fromSnapshot) throw Error("concurrent request");'
)
s = s[:a] + t + s[b:]
s = s.replace(
    "    const relationshipType = existingRelationship.type;",
    """    const relationshipType = existingRelationship.type;
    if(relationshipType!==RelationshipTypes.BLOCKED){
      await opChange(userId,targetId,friend?"remove":incoming?"decline":"cancel");
      if(opSock && opFile && incoming && await opSubject(userId) && await opSubject(targetId)){
       await this.deleteFriendRequest(targetId,userId);
       await this.dispatchRelationshipRemove({userId,targetId:targetId.toString()});
       await this.dispatchRelationshipRemove({userId:targetId,targetId:userId.toString()});
       return;
      }
    }""",
    1,
)

needle = "    return this.cachedSsoService;"
assert s.count(needle) == 1
s = s.replace(
    needle,
    "    if(opSock && opFile)opStart(this.cachedSsoService,this.userService.relationshipService);\n"
    + needle,
)
for module in ["transport.js", "enrollment.js", "reconcile.js"]:
    s += "\n" + Path(__file__).with_name(module).read_text()
Path(sys.argv[2]).write_text(s)
