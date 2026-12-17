import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';
import {mkdtempSync, readFileSync, writeFileSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';
import test from 'node:test';

const asset = name => readFileSync(new URL('../console/' + name, import.meta.url), 'utf8');
const members = JSON.parse(asset('catalog.json'))[0];
const cloudOperation = JSON.parse(asset('cloud.json'))[0];

function setupFixture(catalogFixture) {
  const json = value => ({ok:true, status:200, json:async () => value});
  const settings = {
    guest: true, active: 'one', enterpriseId: '123', hasKey: true,
    credentials: [{id:'one', label:'First', enterpriseId:'123'}, {id:'two', label:'Second', enterpriseId:'456'}],
    cloud: {active:'cloud-one', credentials:[{id:'cloud-one', label:'已保存'}]}
  };
  window.fetch = async (url, options) => {
    if (url.endsWith('catalog.json')) return json(catalogFixture);
    if (url.endsWith('settings')) {
      if (options?.body.get('action') === 'select' || options?.body.get('provider') === 'cloud') {
        return {ok:false, status:409, text:async () => '切换失败'};
      }
      return json(settings);
    }
    if (url.endsWith('send')) return new Promise(resolve => { window.finishSend = value => resolve(json(value)); });
    throw Error('Unexpected request ' + url);
  };
}

async function exerciseConsole() {
  const get = id => document.getElementById(id);
  const check = (condition, message) => { if (!condition) throw Error(message); };
  async function until(predicate) {
    for (let i=0; i<30 && !predicate(); i++) await Promise.resolve();
    check(predicate(), '界面未进入预期状态');
  }
  await until(() => get('form').elements.namedItem('p.keyword'));
  check(!get('guest-exit').hidden && !get('guest-note').hidden && get('account-link').hidden, '访客应能返回测试登录');
  const form = get('form');
  const keyword = form.elements.namedItem('p.keyword');
  form.requestSubmit(form.querySelector('[data-mode=send]'));
  keyword.value = 'next';
  keyword.dispatchEvent(new Event('input', {bubbles:true}));
  window.finishSend({status:200, ms:25, body:'original response'});
  await until(() => !form.querySelector('[data-mode=send]').disabled);
  check(get('output').textContent === 'original response' && !get('output').hidden, '修改参数后丢失响应');
  check(get('status').textContent.includes('参数已更改'), '旧响应缺少标记');

  const picker = get('credential-picker');
  picker.value = 'two';
  picker.dispatchEvent(new Event('change'));
  await until(() => !picker.disabled);
  check(picker.value === 'one' && get('settings').elements.label.value === 'First', '切换失败后凭证和表单不一致');

  get('cloud-tab').click();
  const cloud = get('cloud-settings');
  const cloudPicker = cloud.elements.credentialId;
  cloudPicker.value = 'new';
  cloudPicker.dispatchEvent(new Event('change'));
  cloud.elements.label.value = '未保存的云凭证';
  cloudPicker.value = 'cloud-one';
  cloudPicker.dispatchEvent(new Event('change'));
  await until(() => !cloudPicker.disabled);
  check(cloudPicker.value === 'new' && !cloud.elements.label.disabled, '云凭证切换失败后无法继续编辑草稿');
  get('enterprise-tab').click();
  get('settings').requestSubmit();
  await until(() => !picker.disabled);
  get('cloud-tab').click();
  check(cloud.elements.label.value === '未保存的云凭证', '保存企业配置清空了云凭证草稿');
}

test('console request feedback and credential editing', () => {
  const dir = mkdtempSync(join(tmpdir(), 'workbuddy-console-'));
  try {
    for (const file of ['app.js', 'related.js']) writeFileSync(join(dir, file), asset(file));
    writeFileSync(join(dir, 'fixture.mjs'), `(${setupFixture})(${JSON.stringify([members, cloudOperation])});`);
    const script = `<script type="module">
      import './fixture.mjs';
      import './app.js';
      try { await (${exerciseConsole})(); document.body.textContent = 'PASS'; }
      catch (error) { document.body.textContent = error.stack || error.message; }
    </script>`;
    const html = asset('index.html').replace('<script type="module" src="/console/app.js"></script>', script)
      .replace('<link rel="stylesheet" href="/console/style.css">', '');
    const page = join(dir, 'index.html');
    writeFileSync(page, html);
    const result = execFileSync(process.env.CHROME_BIN || 'google-chrome', [
      '--headless', '--disable-gpu', '--allow-file-access-from-files', '--disable-background-networking',
      '--user-data-dir=' + join(dir, 'profile'), '--virtual-time-budget=5000', '--dump-dom', pathToFileURL(page).href
    ], {encoding:'utf8', stdio:['ignore','pipe','pipe'], timeout:20000});
    assert.equal(result.split('<body>').pop().split('</body>')[0].slice(0,500), 'PASS');
  } finally {
    rmSync(dir, {recursive:true, force:true});
  }
});
