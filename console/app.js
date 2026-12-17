import {attachRelated} from './related.js';
const byId = id => document.getElementById(id);
const form = byId('form');
const element = (tag, text) => {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  return node;
};
let catalog = [], active;
const favoriteKey='codebuddy.console.favorite-operations.v1';
function readFavorites(){
  try {
    const saved=JSON.parse(localStorage.getItem(favoriteKey));
    return new Set(Array.isArray(saved)?saved.filter(id=>typeof id==='string'):[]);
  }catch{return new Set();}
}
let favorites=readFavorites();
function updateFavoriteButton(){
  const button=byId('favorite'), selected=favorites.has(active?.id);
  button.disabled=!active;
  button.setAttribute('aria-pressed',String(selected));
  button.setAttribute('aria-label',selected?'取消收藏当前接口':'收藏当前接口');
  button.textContent=selected?'★ 已收藏':'☆ 收藏';
}
byId('favorite').onclick=()=>{
  if(!active)return;
  if(favorites.has(active.id))favorites.delete(active.id);
  else favorites.add(active.id);
  try{localStorage.setItem(favoriteKey,JSON.stringify([...favorites]));}catch{/* Keep page-local favorites if storage is unavailable. */}
  updateFavoriteButton();drawNav();
};
byId('only-favorites').onchange=drawNav;
window.addEventListener('storage',event=>{
  if(event.key===favoriteKey || event.key===null){
    favorites=readFavorites();updateFavoriteButton();drawNav();
  }
});
const drafts = new Map();
const results = new Map();
let visible = 'send';
const findTerm=byId('find-term');
const output=byId('output');
let searchableBody='', matchIndex=0, matchCount=0;

function paintMatch(scroll) {
  const term=findTerm.value;
  let offset=0, selected=-1;
  matchCount=0;
  while(term && (offset=searchableBody.indexOf(term,offset))!==-1){
    if(matchCount===matchIndex)selected=offset;
    matchCount++;
    offset+=term.length;
  }
  byId('find-count').textContent=term ? (matchCount ? (matchIndex+1)+' / '+matchCount : '未找到') : '';
  byId('find-prev').disabled=byId('find-next').disabled=matchCount<2;
  if(selected<0){output.textContent=searchableBody;return;}
  const mark=element('mark',term);
  output.replaceChildren(searchableBody.slice(0,selected),mark,searchableBody.slice(selected+term.length));
  if(scroll){
    const box=output.getBoundingClientRect(), hit=mark.getBoundingClientRect();
    if(hit.top<box.top || hit.bottom>box.bottom)output.scrollTop+=hit.top-box.top-output.clientHeight/2;
  }
}
function stepMatch(direction){
  if(!matchCount)return;
  matchIndex=(matchIndex+direction+matchCount)%matchCount;
  paintMatch(true);
}
findTerm.oninput=()=>{matchIndex=0;paintMatch(true);};
findTerm.onkeydown=event=>{
  if(event.isComposing || event.keyCode===229)return;
  if(event.key==='Enter'){event.preventDefault();stepMatch(event.shiftKey?-1:1);}
  if(event.key==='Escape'){event.preventDefault();findTerm.value='';matchIndex=0;paintMatch(false);output.focus();}
};
byId('find-next').onclick=()=>stepMatch(1);
byId('find-prev').onclick=()=>stepMatch(-1);
function listPage(op, request, data) {
  if(op.method!=='GET' || !data || !Array.isArray((op.listField && data[op.listField]) || data.items || data.users))return;
  const pageParam=op.params.find(p=>p.in==='query' && ['page','pageNum'].includes(p.name));
  const sizeParam=op.params.find(p=>p.in==='query' && p.name==='pageSize');
  if(!pageParam || !sizeParam)return;
  const field='p.'+pageParam.name;
  const current=Number(data[pageParam.name] ?? (request.get(field) || 1));
  const size=Number(data.pageSize ?? (request.get('p.pageSize') || sizeParam.schema.default));
  const count=data.totalCount ?? data.total;
  if(!Number.isSafeInteger(current) || current<1 || !Number.isSafeInteger(count) || count<0)return;
  const pages=data.totalPage ?? Math.ceil(count/size);
  if(!Number.isSafeInteger(pages) || pages<0)return;
  return {field,current,pages,count};
}
function changePage(delta){
  const result=results.get('send');
  const page=result?.page, send=form.querySelector('[data-mode=send]');
  if(!page || result.outdated || visible!=='send' || send.disabled)return;
  const next=page.current+delta;
  if(next<1 || (delta>0 && next>page.pages))return;
  const field=form.elements.namedItem(page.field);
  field.value=String(next);
  field.dispatchEvent(new Event('input',{bubbles:true}));
  form.requestSubmit(send);
}
byId('page-back').onclick=()=>changePage(-1);
byId('page-forward').onclick=()=>changePage(1);
let preferTable=false;
let renderedRows;
function renderRows(rows){
  const container=byId('response-table');
  if(rows===renderedRows)return;
  renderedRows=rows;
  container.replaceChildren();
  if(!rows)return;
  if(!rows.length){container.append(element('p','本页没有记录。'));return;}
  const sample=rows.slice(0,200);
  const keys=new Set(sample.flatMap(Object.keys));
  const first=['enterpriseUserName','displayName','userName','agentName','AgentName','name','nickname','groupName','modelId','uid','userId','groupId','connectorRef','policyId','id','status','enabled','source'];
  const totalColumns=keys.size;
  const columns=[...first.filter(key=>keys.delete(key)),...keys].slice(0,12);
  const table=element('table');
  const head=table.createTHead().insertRow();
  const labels=new Map(Object.entries({
    enterpriseUserName:'企业成员名称',nickname:'昵称',uid:'UID',source:'来源',accountName:'账号名称',
    pluginEnabled:'插件启用',joinEnterpriseAt:'加入时间',phone:'手机号',email:'邮箱',isCreator:'创建者'
  }));
  for(const key of columns){
    const th=element('th',labels.get(key) || key);th.scope='col';th.title=key;head.append(th);
  }
  const body=table.createTBody();
  for(const row of sample){
    const tr=body.insertRow();
    for(const key of columns){
      const cell=tr.insertCell(), value=Object.hasOwn(row,key)?row[key]:undefined;
      if(value==null || value===''){
        cell.textContent='—';cell.className='empty-value';
      }else if(typeof value==='boolean'){
        const flag=element('span',value?'是':'否');flag.className='table-flag';flag.dataset.on=value;cell.append(flag);
      }else{
        const nested=typeof value==='object';
        const text=nested?JSON.stringify(value,null,2):String(value);
        if(nested || text.length>22 || /[\r\n]/.test(text)){
          const detail=element('details'),preview=element('summary');
          detail.className='table-detail';
          preview.textContent=nested?(Array.isArray(value)?value.length+' 项':Object.keys(value).length+' 个字段'):text.replace(/\s+/g,' ').slice(0,16)+'…';
          preview.title='展开或收起 '+key;
          detail.append(preview,element('pre',text));cell.append(detail);
        }else cell.textContent=text;
      }
    }
  }
  container.append(table);
  if(rows.length>sample.length || totalColumns>columns.length){
    container.append(element('p','表格显示前 '+sample.length+' 条、'+columns.length+' 列，全部字段可在 JSON 中查看。'));
  }
}
byId('view-table').onclick=()=>{preferTable=true;showResult('send');};
byId('view-json').onclick=()=>{preferTable=false;showResult('send');};
function showResult(mode) {
  visible = mode;
  const result = results.get(mode);
  const rows=mode==='send'?result?.rows:undefined;
  const tableVisible=Boolean(rows && preferTable);
  byId('list-views').hidden=!rows;
  byId('view-table').setAttribute('aria-pressed',String(tableVisible));
  byId('view-json').setAttribute('aria-pressed',String(!tableVisible));
  byId('response-table').hidden=!tableVisible;
  renderRows(tableVisible?rows:undefined);
  const page=mode==='send' && !result?.outdated && result?.page;
  byId('page-controls').hidden=!page;
  if(page){
    byId('page-summary').textContent=page.pages>0?'第 '+page.current+' 页 · 共 '+page.pages+' 页 / '+page.count+' 条':'共 0 条';
    byId('page-back').disabled=page.current<=1;
    byId('page-forward').disabled=page.current>=page.pages;
  }
  byId('response-tab').setAttribute('aria-pressed',String(mode === 'send'));
  byId('curl-tab').setAttribute('aria-pressed',String(mode === 'curl'));
  byId('status').textContent = result?.status || (mode === 'send' ? '等待发送请求' : '点击「生成 cURL」查看命令');
  if(result?.outdated) byId('status').textContent += ' · 参数已更改，此请求使用修改前的参数';
  byId('status').dataset.state = result?.state || '';
  byId('edit-request').hidden=!result;
  byId('output').hidden = tableVisible || !result || result.body === undefined;
  const body=mode==='send' ? result?.body || '' : '';
  byId('response-find').hidden=!body || tableVisible;
  if(body!==searchableBody){
    searchableBody=body;matchIndex=0;findTerm.value='';
    paintMatch(false);
  }
  if(!body)output.textContent=result?.body || (result?.body===''?'（空响应）':'');
  delete byId('copy').dataset.copied;
  byId('copy').hidden = !result?.body;
  byId('copy').textContent = mode === 'curl' ? '复制 cURL' : '复制响应';
}
function resetOutput() {
  results.clear();
  showResult('send');
}
byId('response-tab').onclick=()=>showResult('send');
byId('curl-tab').onclick=()=>showResult('curl');
function example(s) {
  if (s.example !== undefined) return s.example;
  if (s.default !== undefined) return s.default;
  if (s.enum) return s.enum[0];
  if (s.type === 'object' || s.properties) return Object.fromEntries(Object.entries(s.properties || {}).map(([k,v]) => [k,example(v)]));
  if (s.type === 'array') return [example(s.items || {})];
  if (s.type === 'integer' || s.type === 'number') return 0;
  return s.type === 'boolean' ? false : '';
}
function field(parent, name, key, schema, required, description) {
  const label = element('label');
  const caption=element('span',name);caption.className='field-caption';label.append(caption);
  let input;
  if (schema.enum || schema.type === 'boolean') {
    input = element('select'); input.add(new Option('请选择',''));
    for (const value of schema.enum || ['true','false']) input.add(new Option(value,value));
  } else {
    input = element('input');
    if (schema.format === 'binary') input.type = 'file';
    else if (schema.type === 'integer') {input.type = 'number'; input.step = '1';}
    if (schema.type === 'array') input = Object.assign(element('textarea'),{rows:2,placeholder:'每行一个值'});
    else if (schema.example !== undefined && input.type !== 'file') input.placeholder = String(schema.example);
  }
  input.name = key; input.required = required;
  label.append(input);
  if (description) label.append(element('small',description));
  parent.append(label);
}
let lookupScope;
function updateLookups() {
  lookupScope?.abort();
  lookupScope = new AbortController();
  if(active && savedSettings) attachRelated(form,active,catalog,lookupScope.signal,consoleFetch);
}
const familyOf=op=>op.action?'cloud':op.path.startsWith('/v2/enterprises/')?'managed':'enterprise';
const familyState=new Map();
const familyTabs=Array.from(document.querySelectorAll('.api-tabs [role=tab]'));
for(const tab of familyTabs){
  tab.onclick=()=>{
    const family=tab.dataset.family;
    const op=familyState.get(family)?.op || catalog.find(item=>familyOf(item)===family);
    if(op && (!active || familyOf(active)!==family))navigateTo(op);
  };
  tab.onkeydown=event=>{
    const index=familyTabs.indexOf(tab);
    const n=familyTabs.length;
    const next={ArrowLeft:(index+n-1)%n,ArrowRight:(index+1)%n,Home:0,End:n-1}[event.key];
    if(next===undefined)return;
    event.preventDefault();familyTabs[next].focus();familyTabs[next].click();
  };
}
function selectOperation(op) {
  if (active === op) return;
  lookupScope?.abort();
  const params=byId('params');
  if(active){
    const draft=document.createDocumentFragment();
    draft.append(...Array.from(params.childNodes));drafts.set(active.id,draft);
  }
  const family=familyOf(op),changedFamily=!active || familyOf(active)!==family;
  if(changedFamily){
    byId('cloud-panel').hidden=family!=='cloud';byId('config-panel').hidden=family==='cloud';
    if(active)familyState.set(familyOf(active),{op:active,search:byId('search').value,favorites:byId('only-favorites').checked});
    const previous=familyState.get(family);
    byId('search').value=previous?.search || '';
    byId('only-favorites').checked=previous?.favorites || false;
    for(const tab of familyTabs){
      const selected=tab.dataset.family===family;
      tab.setAttribute('aria-selected',String(selected));tab.tabIndex=selected?0:-1;
      if(selected)byId('api-panel').setAttribute('aria-labelledby',tab.id);
    }
  }
  active=op;if(changedFamily)drawNav();updateFavoriteButton();resetOutput();byId('title').textContent=op.title;byId('group').textContent=op.group;
  byId('method').dataset.verb=op.method;byId('method').textContent=op.method;byId('path').replaceChildren(...(op.action?'workbuddyenterprise.tencentcloudapi.com / '+op.action:op.path).split(/(\{[^}]+\})/).map(part=>
    part.startsWith('{') ? element('span',part) : document.createTextNode(part)));
  const description=byId('description');
  if(op.descriptionHTML) description.innerHTML=op.descriptionHTML;
  else description.textContent=op.title;
  if(drafts.has(op.id)){params.replaceChildren(drafts.get(op.id));drafts.delete(op.id);}else{
    buildFields(op,params);
  }
  updateLookups();
  for (const b of byId('nav').querySelectorAll('button')) b.setAttribute('aria-current',String(b.dataset.id===op.id));
}
function schemaFields(schema,prefix='') {
  const list=element('dl');list.className='schema-fields';
  for(const [key,item] of Object.entries(schema.properties || {})){
    const path=prefix+key;
    const term=element('dt');term.append(element('code',path));
    term.append(element('small',[item.type,(schema.required||[]).includes(key)?'必填':'可选'].filter(Boolean).join(' · ')));
    const description=element('dd',item.description || '');
    if(item.enum)description.append(element('small','可选值：'+item.enum.join('、')));
    list.append(term,description);
    const child=item.items || item;
    if(child.properties)description.append(schemaFields(child,path+(item.items?'[].':'.')));
  }
  return list;
}
function validateBody(body,schema){
  const hint=byId('body-error');
  let message='', position;
  try {
    const obj=JSON.parse(body.value);
    if(obj===null || typeof obj!=='object' || Array.isArray(obj))message='请求体需要是 JSON 对象。';
    else {
      const missing=(schema.required||[]).filter(k=>!Object.hasOwn(obj,k));
      if(missing.length)message='缺少必填字段：'+missing.join('、');
    }
  } catch(error) {
    const match=/position (\d+)/i.exec(error.message);
    if(match)position=Number(match[1]);
    else if(/end of JSON/i.test(error.message))position=body.value.length;
    message='JSON 格式有误，请检查引号、逗号和括号。';
    if(position!==undefined){
      const lines=body.value.slice(0,position).split('\n');
      message='第 '+lines.length+' 行，第 '+(lines.at(-1).length+1)+' 列：'+message;
    }
  }
  if(!message)return true;
  hint.textContent=message;hint.hidden=false;body.setAttribute('aria-invalid','true');
  body.focus();
  if(position!==undefined)body.setSelectionRange(position,Math.min(position+1,body.value.length));
  return false;
}
function buildFields(op,params){
  for (const [kind,title] of [['path','路径参数'],['query','查询参数']]){
    const fields=op.params.filter(p=>p.in===kind && p.name!=='enterpriseId');if (!fields.length) continue;
    const grid=element('div');grid.className='fields';params.append(element('h3',title),grid);
    const optional=fields.filter(p=>!p.required);
    const extra=kind==='query' && optional.length>5 ? optional.slice(3) : [];
    for(const p of fields.filter(p=>!extra.includes(p)))field(grid,p.name,'p.'+p.name,p.schema,p.required,p.description);
    if(extra.length){
      const detail=element('details');detail.className='extra-fields';
      const summary=element('summary'), more=element('div');more.className='fields';
      for(const p of extra)field(more,p.name,'p.'+p.name,p.schema,false,p.description);
      const update=()=>{
        const count=Array.from(more.querySelectorAll('[name]')).filter(input=>input.value!=='').length;
        summary.textContent='更多查询参数（'+extra.length+'）'+(count?' · 已填 '+count+' 项':'');
      };
      more.addEventListener('input',update);update();detail.append(summary,more);params.append(detail);
    }
  }
  if (op.mime==='application/json'){
    const toolbar=element('div');toolbar.className='body-toolbar';
    const label=element('label','请求体 · JSON'),body=element('textarea');
    body.id='request-body';label.htmlFor=body.id;
    body.name='body';body.spellcheck=false;body.required=op.required;
    body.value=JSON.stringify(example(op.schema),null,2);
    const compactRows=Math.min(10,Math.max(4,body.value.split('\n').length));
    body.rows=compactRows;
    const expand=element('button','展开编辑区');expand.type='button';expand.className='secondary';
    expand.setAttribute('aria-controls',body.id);expand.setAttribute('aria-expanded','false');
    expand.onclick=()=>{
      const expanded=expand.getAttribute('aria-expanded')!=='true';
      body.style.removeProperty('height');
      body.rows=expanded?Math.max(18,Math.min(32,body.value.split('\n').length)):compactRows;
      expand.setAttribute('aria-expanded',String(expanded));
      expand.textContent=expanded?'收起编辑区':'展开编辑区';
    };
    toolbar.append(label,expand);
    const hint=element('p');hint.id='body-error';hint.hidden=true;hint.setAttribute('role','alert');
    body.setAttribute('aria-describedby',hint.id);
    body.addEventListener('input',()=>{hint.hidden=true;body.removeAttribute('aria-invalid');});
    const detail=element('details');detail.className='field-reference';detail.append(element('summary','查看字段说明与必填项'),schemaFields(op.schema));
    params.append(toolbar,body,hint,detail);
  }
  if(op.mime==='multipart/form-data'){
    params.append(element('h3','表单与文件'));
    for(const [k,s] of Object.entries(op.schema.properties)) field(params,k,'f.'+k,s,(op.schema.required||[]).includes(k),s.description);
  }
  if(!params.childElementCount)params.append(element('p','此接口只需公共配置中的企业 ID 和 Key。'));
}
function navigateTo(op) {
  if(active!==op) history.pushState(null,'','#'+encodeURIComponent(op.id));
  selectOperation(op);
  if(narrow.matches)byId('directory').open=false;
}
function locationOperation() {
  let id;
  try { id=decodeURIComponent(location.hash.slice(1)); } catch { return catalog[0]; }
  return catalog.find(op=>op.id===id) || catalog[0];
}
window.addEventListener('popstate',()=>{
  if(!catalog.length)return;
  selectOperation(locationOperation());
  drawNav();
});
function drawNav(){
  const term=byId('search').value.trim().toLowerCase(),nav=byId('nav');nav.replaceChildren();
  const groups=new Map();
  const onlyFavorites=byId('only-favorites').checked;
  const words=term.split(/\s+/).filter(Boolean);
  const operations=active?catalog.filter(op=>familyOf(op)===familyOf(active)):[];
  byId('favorite-count').textContent=operations.filter(op=>favorites.has(op.id)).length;
  for(const op of operations){
    if(onlyFavorites && !favorites.has(op.id))continue;
    const searchable=[op.group,op.title,op.id].join(' ').toLowerCase();
    if(!words.every(word=>searchable.includes(word)))continue;
    if(!groups.has(op.group)){
      const group=element('details');group.open=onlyFavorites||Boolean(term)||op.group===active?.group;group.append(element('summary',op.group));
      groups.set(op.group,group);nav.append(group);
    }
    const b=element('button');const verb=element('span',op.method);verb.className='verb';verb.dataset.verb=op.method;b.append(verb,element('span',op.title));b.type='button';b.dataset.id=op.id;
    b.setAttribute('aria-current',String(op===active));b.onclick=()=>navigateTo(op);groups.get(op.group).append(b);
  }
  byId('count').textContent=nav.querySelectorAll('button').length+' 个接口';
  byId('reset-filters').hidden=groups.size>0 || (!term && !onlyFavorites);
  if(!groups.size){
    const empty=onlyFavorites && !operations.some(op=>favorites.has(op.id));
    nav.append(element('p',empty?'还没有收藏。点击接口标题旁的「收藏」即可添加。':onlyFavorites?'收藏中没有匹配的接口。':'没有匹配的接口。'));
  }
}
byId('reset-filters').onclick=()=>{
  byId('search').value='';
  byId('only-favorites').checked=false;
  drawNav();
  byId('search').focus();
};
const narrow=matchMedia('(max-width:740px)');
byId('directory').open=!narrow.matches;
narrow.addEventListener('change',()=>{byId('directory').open=!narrow.matches;});
document.addEventListener('keydown',event=>{
  if(event.key==='/' && !event.ctrlKey && !event.metaKey && !event.altKey && !event.target.closest('input,textarea,select,[contenteditable]')){
    event.preventDefault();byId('directory').open=true;byId('search').focus();
  }
});
const settings = byId('settings');
let savedSettings = false;
const picker=byId('credential-picker');
let currentCredential='';
let editingCredential='new';
const cloudForm=byId('cloud-settings');
const cloudPicker=cloudForm.elements.credentialId;
let cloudReady=false;
let editingCloudCredential='new';
function editCloudCredential(){
  const adding=cloudPicker.value==='new';
  byId('cloud-fields').hidden=!adding;
  for(const input of byId('cloud-fields').querySelectorAll('input'))input.disabled=!adding;
  cloudForm.querySelector('button').hidden=!adding;
}
function displayCloudSettings(data){
  cloudForm.reset();
  cloudPicker.replaceChildren(...data.credentials.map(c=>new Option(c.label,c.id)),new Option('＋ 添加云凭证','new'));
  cloudPicker.value=data.active || 'new';
  editingCloudCredential=cloudPicker.value;
  cloudReady=Boolean(data.active);
  editCloudCredential();
  byId('cloud-label').textContent=cloudReady?cloudPicker.selectedOptions[0].textContent:'待配置';
  byId('cloud-panel').open=!cloudReady;
  byId('cloud-status').textContent='';
}
async function saveCloud(){
  const values=new URLSearchParams(new FormData(cloudForm));values.set('provider','cloud');
  cloudReady=false;resetOutput();
  const controls=Array.from(cloudForm.elements);
  controls.forEach(c=>c.disabled=true);
  try{
    const res=await consoleFetch('/console/settings',{method:'POST',body:values});
    if(!res.ok)throw Error(await res.text());
    displayCloudSettings((await res.json()).cloud);
  }catch(err){
    cloudPicker.value=editingCloudCredential;
    cloudReady=editingCloudCredential!=='new' && byId('session-notice').hidden;
    byId('cloud-status').textContent=err.message;
  }
  finally{controls.forEach(c=>c.disabled=false);editCloudCredential();}
}
cloudPicker.onchange=()=>{
  cloudReady=false;resetOutput();editCloudCredential();
  if(cloudPicker.value!=='new')saveCloud();
  else {editingCloudCredential='new';cloudForm.elements.label.focus();}
};
cloudForm.onsubmit=e=>{e.preventDefault();saveCloud();};
function displayEnterpriseSettings(data) {
  currentCredential=data.active || '';
  const items=data.credentials || [];
  const selected=items.find(c=>c.id===currentCredential);
  picker.replaceChildren(...items.map(c=>new Option(c.label+' · '+c.enterpriseId,c.id)),new Option('＋ 添加凭证','new'));
  picker.value=currentCredential || 'new';
  editingCredential=picker.value;
  settings.elements.label.value=selected?.label || '';
  settings.elements.enterpriseId.value = data.enterpriseId;
  settings.elements.key.value = '';
  settings.elements.key.placeholder = data.hasKey ? '已保存，输入新 Key 可替换' : 'pt_… 或 ck_…';
  settings.elements.key.required = !data.hasKey;
  savedSettings = Boolean(data.hasKey && data.enterpriseId);
  byId('config-panel').open=!savedSettings;
  byId('config-label').textContent=savedSettings ? (selected?.label || '企业')+' · '+data.enterpriseId : '待配置';
  byId('settings-status').textContent = savedSettings ? '所有接口使用此配置' : '请先保存企业 ID 和 Key';
}
function displaySettings(data){
  byId('account-link').hidden=!!data.guest;
  byId('guest-exit').hidden=byId('guest-note').hidden=!data.guest;
  displayCloudSettings(data.cloud);
  displayEnterpriseSettings(data);
}
settings.addEventListener('input',event=>{if(event.target===picker)return;savedSettings=false;lookupScope?.abort();resetOutput();byId('settings-status').textContent='有未保存的更改';});
picker.onchange=()=>{
  const previouslySaved=savedSettings;
  savedSettings=false;lookupScope?.abort();resetOutput();
  if(picker.value==='new'){
    editingCredential='new';
    settings.elements.label.value='';settings.elements.key.value='';
    settings.elements.key.required=true;settings.elements.key.placeholder='pt_… 或 ck_…';
    byId('settings-status').textContent='填写名称和 Key，保存后使用新凭证';
    settings.elements.label.focus();return;
  }
  persistSettings(new URLSearchParams({action:'select',credentialId:picker.value}),previouslySaved);
};
settings.onsubmit=event=>{
  event.preventDefault();
  persistSettings(new URLSearchParams(new FormData(settings)));
};
async function persistSettings(values,previouslySaved=false){
  const controls=Array.from(settings.elements);
  controls.forEach(control=>control.disabled=true);
  try{
    const res=await consoleFetch('/console/settings',{method:'POST',body:values});
    if(!res.ok)throw Error(await res.text());
    displayEnterpriseSettings(await res.json());updateLookups();resetOutput();
  }catch(err){
    if(values.get('action')==='select'){
      picker.value=editingCredential;
      savedSettings=previouslySaved && byId('session-notice').hidden;
      updateLookups();
    }
    byId('settings-status').textContent=err.message;
  }
  finally{controls.forEach(control=>control.disabled=false);}
};
form.addEventListener('input',event=>{
  if(!event.target.name)return;
  const last=results.get('send');
  if(last?.body!==undefined || last?.state==='loading') last.outdated=true;
  else results.delete('send');
  results.delete('curl');
  showResult('send');
});
byId('search').oninput=drawNav;
byId('search').onkeydown=event=>{
  if(event.isComposing || event.keyCode===229)return;
  if(event.key==='Escape'){event.preventDefault();event.target.value='';drawNav();}
  if(event.key==='Enter'){
    const matches=byId('nav').querySelectorAll('button');
    if(matches.length===1){event.preventDefault();matches[0].click();byId('favorite').focus();}
  }
};
form.onsubmit=async e=>{
  e.preventDefault();if(!active)return;
  if(!byId('session-notice').hidden){byId('session-notice').querySelector('a').focus();return;}
  if(active.action && !cloudReady){byId('cloud-panel').open=true;cloudPicker.focus();return;}
  if(!active.action && !savedSettings){byId('config-panel').open=true;byId('settings-status').textContent='请先保存公共配置';settings.elements.enterpriseId.focus();return;}
  const body=form.elements.namedItem('body');
  if(body && (body.required || body.value.trim()) && !validateBody(body,active.schema))return;
  const mode=e.submitter?.dataset.mode||'send';
  const payload=new FormData(form);payload.set('operation',active.id);
  for(const p of active.params.filter(p=>p.schema.type==='array')){
    const k='p.'+p.name, values=String(payload.get(k)||'').split(/\r?\n/).filter(Boolean);
    payload.delete(k);for(const v of values) payload.append(k,v);
  }
  const pending={state:'loading',status:mode==='send'?'请求中…':'正在生成 cURL…'};
  results.set(mode,pending);showResult(mode);
  byId('result').scrollIntoView({block:'nearest'});
  const buttons=form.querySelectorAll('button[type=submit]');buttons.forEach(b=>b.disabled=true);
  const trigger=form.querySelector('[data-mode="'+mode+'"]'), normalLabel=trigger.textContent;
  trigger.setAttribute('aria-busy','true');trigger.textContent=mode==='send'?'正在发送…':'正在生成…';
  try{
    const res=await consoleFetch('/console/'+mode,{method:'POST',body:payload});
    if(!res.ok)throw Error(await res.text());
    const result=await res.json();if(results.get(mode)!==pending)return;
    if(mode==='send'){
      let status='HTTP '+result.status+' · '+result.ms+' ms';
      let failed=result.status<200 || result.status>=300;
      if(result.status===401)status+=active.action?' · 腾讯云鉴权失败，请核对腾讯云凭证':' · 企业 API 授权失败，请核对公共配置中的 Key';
      let page, rows;
      if(result.truncated)status+=' · 仅显示前 4 MiB';
      else {
        let envelope;
        try{
          envelope=JSON.parse(result.body,(_key,value,context)=>{
            if(Number.isInteger(value) && !Number.isSafeInteger(value))return context?.source ?? '长整数（见 JSON）';
            return value;
          });
        }catch{/* Plain text responses have no business code. */}
        if(active.action && envelope?.Response?.Error){
          failed=true;status+=' · '+envelope.Response.Error.Code+' · '+envelope.Response.Error.Message;
        }
        if(envelope?.code!=null && String(envelope.code)!=='0'){
          failed=true;
          status+=' · 业务错误 '+envelope.code+(typeof envelope.msg==='string'?' · '+envelope.msg:'');
        }
        if(!failed && (envelope?.code==null || Number(envelope.code)===0)){
          page=listPage(active,payload,envelope?.data);
          const items=envelope?.Response?.[active.listField] || (active.listField && envelope?.data?.[active.listField]) || envelope?.data?.items || envelope?.data?.users;
          if((active.action || active.method==='GET') && Array.isArray(items) && items.every(row=>row && typeof row==='object' && !Array.isArray(row)))rows=items;
        }
      }
      results.set(mode,{body:result.body,status,page,rows,outdated:pending.outdated,state:failed?'error':'success'});
    }else{
      results.set(mode,{body:result.curl,status:active.action?'命令已签名，请在 5 分钟内执行；修改请求体后需重新生成。':'命令包含企业 Key。上传文件时，请在文件所在目录运行。'});
    }
    showResult(visible);
  }catch(err){
    if(results.get(mode)===pending){results.set(mode,{status:err.message,state:'error',outdated:pending.outdated});showResult(visible);}
  }
  finally{trigger.removeAttribute('aria-busy');trigger.textContent=normalLabel;buttons.forEach(b=>b.disabled=false);}
};
const lastParameter=new WeakMap();
form.addEventListener('focusin',event=>{
  if(active && event.target.matches('#params :is(input,textarea,select)[name]'))lastParameter.set(active,event.target);
});
byId('edit-request').onclick=()=>{
  let field=lastParameter.get(active);
  if(!field || !form.contains(field) || field.disabled){
    field=form.querySelector('#params :is(input,textarea,select)[name]:not(:disabled)') || form.querySelector('[data-mode=send]');
  }
  for(let parent=field.parentElement;parent && parent!==form;parent=parent.parentElement){
    if(parent.tagName==='DETAILS')parent.open=true;
  }
  field.focus({preventScroll:true});
  field.scrollIntoView({block:'center'});
};
byId('copy').onclick=async()=>{
  const result=results.get(visible);
  try{await navigator.clipboard.writeText(result.body);if(results.get(visible)===result){byId('copy').textContent='已复制';byId('copy').dataset.copied='true';}}
  catch{byId('status').textContent='浏览器未允许复制，请选中下方命令复制。';}
};
async function consoleFetch(url,options){
  if(options?.body instanceof FormData && (url==='/console/send' || url==='/console/curl')){
    options.body.set('credentialId',active?.action?cloudPicker.value:currentCredential);
  }
  const response=await fetch(url,options);
  if(response.status===401){
    const notice=byId('session-notice');
    if(notice.hidden){
      notice.hidden=false;
      savedSettings=false;
      lookupScope?.abort();
      resetOutput();
      notice.scrollIntoView({block:'nearest'});
    }
    throw Error('测试台登录已过期。');
  }
  return response;
}
async function loadCatalog(){
  const res=await consoleFetch('/console/catalog.json');
  if(!res.ok)throw Error(await res.text());
  catalog=await res.json();selectOperation(locationOperation());drawNav();
}
let checkingSession=false;
async function checkSession(){
  const notice=byId('session-notice');
  if(notice.hidden || checkingSession)return;
  checkingSession=true;
  byId('check-session').disabled=true;
  try{
    const response=await consoleFetch('/console/settings');
    if(!response.ok)throw Error(await response.text());
    const config=await response.json();
    if(!catalog.length)await loadCatalog();
    displaySettings(config);updateLookups();
    notice.hidden=true;byId('session-status').textContent='';
    byId('settings-status').textContent=savedSettings?'已恢复登录，可以继续测试':'已恢复登录，请保存本次会话的公共配置。';
    if(!savedSettings)settings.elements.enterpriseId.focus();
  }catch(err){byId('session-status').textContent=err.message;}
  finally{checkingSession=false;byId('check-session').disabled=false;}
}
byId('check-session').onclick=checkSession;
window.addEventListener('focus',checkSession);
(async()=>{
  try{
    const config=await consoleFetch('/console/settings');if(!config.ok)throw Error(await config.text());displaySettings(await config.json());
    await loadCatalog();
  }catch(err){byId('title').textContent='接口目录加载失败';byId('status').textContent=err.message;}
})();
