// SPDX-License-Identifier: AGPL-3.0-or-later
// Disposable stock Chromium sessions only. Launch with fake camera and mic,
// grant fake media permission, and allow autoplay in an isolated network.
const assert = require('node:assert/strict');

async function observe(page) {
  await page.addInitScript(() => {
    const pcs = new Set();
    window.RTCPeerConnection = new Proxy(window.RTCPeerConnection, {
      construct(target, args, receiver) {
        const pc = Reflect.construct(target, args, receiver);
        pcs.add(pc);
        return pc;
      },
    });
    // Inspect decoded samples locally. Never connect these meters to a
    // speaker, collect identities, or persist the samples themselves.
    const meters = new Map();
    let audio;
    window.callProbe = async (sampleMs) => {
      const result = {protocols:[], active:0, audioBytes:0, samples:0, frames:0, peak:0, videoTracks:0};
      const current = new Set();
      for (const pc of pcs) {
        if (pc.connectionState !== 'connected') continue;
        result.active++;
        const stats = await pc.getStats();
        for (const row of stats.values()) {
          if (row.type === 'transport' && row.selectedCandidatePairId) {
            const pair = stats.get(row.selectedCandidatePairId);
            const remote = stats.get(pair?.remoteCandidateId);
            if (remote?.protocol) result.protocols.push(remote.protocol);
          }
          if (row.type !== 'inbound-rtp') continue;
          if (row.kind === 'video') {
            result.frames += row.framesDecoded || 0;
            result.videoTracks++;
          }
          if (row.kind === 'audio') {
            result.audioBytes += row.bytesReceived || 0;
            result.samples += row.totalSamplesReceived || 0;
          }
        }
        for (const {track} of pc.getReceivers()) {
          if (track?.kind !== 'audio' || track.readyState !== 'live') continue;
          current.add(track);
          if (!meters.has(track)) {
            audio ??= new AudioContext();
            await audio.resume();
            const source = audio.createMediaStreamSource(new MediaStream([track]));
            const analyser = audio.createAnalyser();
            source.connect(analyser);
            meters.set(track, {source, analyser});
          }
        }
      }
      for (const [track, meter] of meters) {
        if (current.has(track)) continue;
        meter.source.disconnect();
        meters.delete(track);
      }
      const buf = new Float32Array(2048);
      const end = performance.now() + sampleMs;
      while (performance.now() < end) {
        for (const {analyser} of meters.values()) {
          analyser.getFloatTimeDomainData(buf);
          for (const value of buf) result.peak = Math.max(result.peak, Math.abs(value));
        }
        await new Promise(resolve => setTimeout(resolve, 40));
      }
      return result;
    };
  });
}

async function checkCall(north, south, {isolated, fakeMedia, protocol, withPolicyOutage} = {}) {
  assert.equal(isolated, true);
  assert.equal(fakeMedia, true);
  assert(['tcp','udp'].includes(protocol));
  const clients = [north, south];
  for (const [i,p] of clients.entries()) {
    assert.equal(new URL(p.url()).origin, 'https://127.0.0.1:18443');
    const body = await p.locator('body').innerText();
    assert(body.includes(i ? 'LabSouth' : 'LabNorth'));
    assert(body.includes('Voice channels'));
    assert.equal(await p.evaluate(() => typeof window.callProbe), 'function');
  }
  const both = ms => Promise.all(clients.map(p => p.evaluate(n => window.callProbe(n), ms)));
  const pause = ms => new Promise(resolve => setTimeout(resolve, ms));
  const click = async (p, label) => {
    await p.bringToFront();
    await p.locator('[aria-label="' + label + '"]').filter({visible:true}).first().click({timeout:8000});
  };
  const disconnect = async p => {
    if (await p.locator('[aria-label="Disconnect"]').count()) await click(p, 'Disconnect');
  };
  const results = {};
  try {
    for (const p of clients) {
      await p.bringToFront();
      const join = p.getByText('Join voice channel', {exact:true}).filter({visible:true});
      if (await join.count()) await join.first().click();
      else await p.getByText('General', {exact:true}).filter({visible:true}).first().click();
      await p.getByText('In voice chat', {exact:true}).first().waitFor({timeout:18000});
    }
    for (const p of clients) {
      await click(p, 'Turn on camera');
      await p.getByText('Turn on camera', {exact:true}).filter({visible:true}).last().click();
    }
    await Promise.all(clients.map(p => p.waitForFunction(async () => {
      const stats = await window.callProbe(0);
      return stats.frames > 0 && stats.samples > 0;
    }, null, {timeout:20000})));
    const before = await both(0);
    const during = await both(2400);
    const after = await both(0);
    results.media = after.map((row, i) => {
      assert(row.audioBytes > before[i].audioBytes);
      assert(row.samples > before[i].samples);
      assert(row.frames > before[i].frames);
      assert(during[i].peak > 0.01);
      assert(row.protocols.includes(protocol), 'unexpected ICE transport: '+row.protocols.join(','));
      return {protocol, audioSamples:row.samples-before[i].samples, frames:row.frames-before[i].frames};
    });
    await click(north, 'Mute microphone');
    await pause(1800);
    const muted = await both(2100);
    assert(muted[0].peak > 0.01 && muted[1].peak < 0.001);
    await click(north, 'Unmute microphone');
    await pause(1500);
    assert((await both(2300)).every(row => row.peak > 0.01));
    results.mute = true;
    await click(north,'Turn off camera');
    await pause(2500);
    const video = await both(0);
    assert(video[0].frames > after[0].frames && video[1].videoTracks === 0);
    results.cameraOff = true;
    if (withPolicyOutage) {
      await withPolicyOutage(async () => {
        const start = Date.now();
        while ((await both(0)).some(row => row.active)) {
          assert(Date.now()-start < 16000, 'media remained active after policy loss');
          await pause(350);
        }
        results.removalMs = Date.now()-start;
        for (let n=0; n<24; n++) {
          await pause(500);
          assert((await both(0)).every(row => row.active === 0), 'reconnected without policy');
        }
      });
      assert(results.removalMs !== undefined);
    }
    return results;
  } finally {
    await Promise.allSettled(clients.map(disconnect));
  }
}
module.exports = {observe, checkCall};
