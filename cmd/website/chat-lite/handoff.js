// Loaded only in the Community browser, never by the HOME applet.
window.startChatHandoff = function (el, label, request, later, reset, enter, cancel, handoff, id) {
  'use strict';
  function poll() {
    if (Date.now() >= handoff.pending.end) return cancel('Code expired. Try again.');
    request('POST',handoff.pending.path + '/status',handoff.pending.body,function (s,d) {
      if (!s || s === 429 || s >= 500) return later(poll, 10000);
      if (s === 200 && d && d.status === 'pending') return later(poll, 3000);
      if (s !== 200 || !d || d.status !== 'completed' || !id(d.user_id) ||
          typeof d.token !== 'string' || !/^[!-~]+$/.test(d.token)) return reset('Sign-in ended. Try again.');
      enter(d);
    });
  }
  el('start').onclick = function () {
    if (handoff.pending) return cancel('Sign-in cancelled.');
    el('start').disabled = true;
    request('POST','auth/handoff/initiate',{},function (s,d) {
      if (s === 429) return reset('Too many requests. Wait a minute before trying again.');
      if (s < 200 || s >= 300 || !d || d.return_method !== 'code' ||
          !/^[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{6}-[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{6}$/.test(d.code) ||
          !/^[A-Za-z0-9_-]{43}$/.test(d.poll_secret)) return reset('Could not start sign-in. Try again.');
      handoff.pending = {path:'auth/handoff/'+d.code,body:{poll_secret:d.poll_secret},end:Date.now()+300000};
      label('notice','On another device, open community.openpak.org/login?handoff=1 and enter this code. Only approve your own sign-in.');
      label('code',d.code);
      label('start','Cancel');
      el('start').disabled = false;
      later(poll,3000);
    });
  };
};
