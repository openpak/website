// Feed the real, authenticated Go template to an isolated browser. No external
// network or account is used. See TestCommunityBrowser for the entry point.
const { chromium } = require('playwright-core');
const fs = require('node:fs');
const assert = require('node:assert/strict');

(async () => {
  const html = fs.readFileSync(0,'utf8');
  const browser = await chromium.launch({executablePath:process.env.CHROMIUM || undefined});
  try {
    const page = await browser.newPage();
    const errors = [], commands = [];
    let welcome = true, revoked = false, saving = false, failed = false;
    const event = {id:'Mario Kart 8 Deluxe · Switch/73',title:'Weekend Cup',game:'Mario Kart 8 Deluxe · Switch',channel:'mario-kart',
      start:new Date(Date.now()-60000),end:new Date(Date.now()+3600000),code:'1234'};
    page.on('pageerror',err=>errors.push(err.message));
    await page.route('**/*',async r=>{
      const req=r.request(),url=new URL(req.url());
      if (url.pathname==='/account/community') {
        if(req.method()==='GET') return r.fulfill({body:html,contentType:'text/html'});
        const form=new URLSearchParams(req.postData());
        assert(form.get('csrf'));
        const c=JSON.parse(form.get('command'));
        commands.push(c);
        if(revoked) return r.fulfill({status:403});
        if(c.action==='send'&&!failed){failed=true;return r.fulfill({status:503});}
        if(c.action==='preview') return r.fulfill({json:{preview:{name:''},posts:[],channels:[]}});
        if(c.action==='remind') saving=true;
        if(c.action==="dismiss_welcome")welcome=false;
        const active=c.channel==='mario-kart';
        return r.fulfill({json:{welcome,channel:c.channel,roles:['admin'],channels:[
          {name:'updates',category:'start',history:true},{name:'rules',category:'start',history:true},
          {name:'welcome',category:'start',history:true},
          {name:'mario-kart',category:'racing',private:true,manage:true,write:true,history:true,react:true}
        ],posts:active?[{id:2,author:'player-id',created:new Date(),body:'Private <img src=x>'}]:[],
        events:[{...event,remind:saving}],older:active&&!c.before?2:undefined}});
      }
      const path='web'+url.pathname;
      if(url.pathname.startsWith('/static/')&&fs.existsSync(path))return r.fulfill({path});
      return r.abort();
    });
    await page.goto('https://openpak.org/account/community');
    const click=label=>page.getByRole('button',{name:label,exact:true}).click();
    await page.locator('#member-welcome').waitFor();
    assert.equal(await page.getByRole('link',{name:'Setup guides'}).getAttribute('href'),'https://docs.openpak.org/players/setup/');
    await click('Read rules');
    await page.getByText('Respect other players.').waitFor();
    await click('Updates');
    await click('Got it');
    await page.locator('#member-welcome').waitFor({state:'hidden'});
    assert(commands.some(c=>c.action==='dismiss_welcome'&&c.channel==='updates'));
    await page.getByText('Share to OpenVerse').click();
    assert.doesNotMatch(await page.locator('#channels').textContent(),/welcome/i);
    const composer=await page.getByRole('link',{name:'Open composer'}).getAttribute('href');
    assert.match(composer,/^https:\/\/verse\.openpak\.org\/new\?community=\d+&event=mk8d-73$/);
    await click('Remind me');
    await page.getByText('Reminder · Mario Kart',{exact:false}).waitFor();
    await click('Find players');
    await click('Plan a room');
    await click('Send');
    await page.locator('#channel').waitFor({state:'hidden'});
    await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));
    await page.getByText('Delivery unconfirmed.',{exact:false}).waitFor();
    await click('Send');
    await page.waitForFunction(()=>document.querySelector('#feedback').textContent.includes('send'));
    assert(commands.some(c=>c.action==='send'&&c.event===event.id&&c.capacity===4&&c.channel==='mario-kart'));
    const sends=commands.filter(c=>c.action==='send');assert.equal(sends.length,2);assert.equal(sends[0].nonce,sends[1].nonce);
    assert.equal(await page.locator('#posts img').count(),0);
    await page.locator('#policy summary').click();
    await page.locator('#exception input').fill('tester');
    await click('Check current access');
    await page.locator('#inspection').getByText('Hidden').waitFor();
    for(const width of [320,390,768,1200]){
      await page.setViewportSize({width,height:820});
      assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth-window.innerWidth),0,'overflow at '+width);
    }
    await page.locator('#compose input[aria-label=Message]').fill('sensitive draft');
    revoked=true;
    await click('Older messages');
    await page.locator('#channel').waitFor({state:'hidden'});
    assert.equal(await page.locator('#compose input[aria-label=Message]').inputValue(),'');
    for(const id of ['events','posts','inspection','channels'])assert.equal(await page.locator('#'+id).textContent(),'');
    assert.deepEqual(errors,[]);
  } finally {await browser.close();}
})().catch(err=>{console.error(err);process.exitCode=1;});
