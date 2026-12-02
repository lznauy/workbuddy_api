// The list contract is explicit: IDs with similar names can refer to different resources.
const prefix = '/enterprises/{enterpriseId}/';
function relation(path, field) {
  const list = (endpoint, id, label, extra = {}) => ({endpoint, id, label, ...extra});
  const managed='/v2/enterprises/{enterpriseId}/managedagent/';
  if(path.startsWith(managed) && field==='agentId'){
    return list('agents','agentId','agentName',{base:managed,rows:'agentSet'});
  }
  if(!path.startsWith(prefix))return;
  const resource = path.slice(prefix.length);
  if (field === 'modelId') {
    const root = resource.split('/{modelId}')[0];
    if (['openapi/models','openapi/models/custom','openapi/models/builtin'].includes(root))
      return list(root, 'modelId', 'displayName');
  }
  if (field === 'groupId') return list('openapi/groups','groupId','groupName');
  if (field === 'userId') {
    if (resource.startsWith('users/')) return list('users','uid','nickname',{rows:'users'});
    if (resource === 'openapi/models/available') return list('openapi/members','userId','userName');
  }
  if (field === 'policyId') return list('openapi/connector-policies','policyId','name');
  if (field === 'connectorRef') {
    const all = /\/(toggle|visibility)$/.test(resource);
    return list('openapi/connectors','connectorRef','displayName',{
      source:all?'all':'custom', oauth:resource.endsWith('/oauth-redirect-url')
    });
  }
  for (const type of ['skill','expert']) {
    if (!resource.startsWith('openapi/'+type)) continue;
    if (field === 'categoryId' || (field === 'id' && resource.startsWith('openapi/'+type+'-categories/')))
      return list('openapi/'+type+'-categories','id','name');
    if (field === type+'Ref') return list('openapi/'+type+'s',type+'Id','displayName',{source:'custom'});
  }
}

// Keep the submitted field editable; selectors only supply values to it.
export function attachRelated(form, operation, catalog, lifecycle, consoleFetch) {
  for (const input of Array.from(form.elements)) {
    if (!/^[pf]\./.test(input.name)) continue;
    const spec = relation(operation.path,input.name.slice(2));
    if (!spec) continue;
    const list = catalog.find(op=>op.id==='GET '+(spec.base || prefix)+spec.endpoint);
    if (!list) continue;
    const container = document.createElement('div');
    container.className='related';
    const picker=document.createElement('select');
    picker.setAttribute('aria-label',list.title+'：选择并填入 '+input.name.slice(2));
    const action=document.createElement('button');action.type='button';action.className='secondary';
    const status=document.createElement('small');status.setAttribute('role','status');
    const filter=document.createElement('input');
    filter.type='search';filter.placeholder='筛选已加载的名称或 ID';
    filter.setAttribute('aria-label',list.title+'：筛选已加载的选项');
    filter.hidden=true;
    filter.addEventListener('keydown',event=>{if(event.key==='Enter')event.preventDefault();});
    container.append(filter,picker,action,status);
    input.closest('label').after(container);
    const source=form.elements.namedItem('p.source');
    const pageKey=list.params.find(p=>['page','pageNum'].includes(p.name))?.name;
    let page=1, more=false, controller;
    const options=new Map();
    function displayOptions(){
      const term=filter.value.trim().toLocaleLowerCase();
      picker.replaceChildren(new Option('从列表选择…',''));
      for(const [id,text] of options){
        if(text.toLocaleLowerCase().includes(term))picker.add(new Option(text,id));
      }
      const count=picker.options.length-1;
      picker.value=input.value;
      if(picker.selectedIndex<0)picker.selectedIndex=0;
      picker.disabled=!count;
      filter.hidden=options.size===0 && !term;
      status.textContent=list.title+' · '+(term?'匹配 '+count+' / '+options.size+' 项':'已加载 '+options.size+' 项')+(more?'，可加载更多':'')+'，也可手填';
    }
    filter.oninput=displayOptions;
    const reset=()=>{
      picker.replaceChildren(new Option('从列表选择…',''));
      options.clear();picker.disabled=true;page=1;more=false;
    };
    async function load(append=false) {
      controller?.abort();
      const current=new AbortController();controller=current;
      if(!append)reset();
      action.disabled=true;action.textContent='加载中…';delete container.dataset.error;status.textContent='正在查询：'+list.title;
      const payload=new FormData();
      payload.set('operation',list.id);
      if(spec.source)payload.set('p.source',source?.value || spec.source);
      if(pageKey){payload.set('p.'+pageKey,String(page));payload.set('p.pageSize','20');}
      try{
        const response=await consoleFetch('/console/send',{method:'POST',body:payload,signal:current.signal});
        if(!response.ok)throw Error(await response.text());
        const result=await response.json();
        if(result.status<200 || result.status>=300)throw Error('HTTP '+result.status);
        if(result.truncated)throw Error('列表响应超过显示上限');
        const data=JSON.parse(result.body,(k,v,context)=>{
          if(typeof v==='number' && Number.isInteger(v) && !Number.isSafeInteger(v)){
            if(!context?.source)throw Error('浏览器无法精确读取长整数 ID');
            return context.source;
          }
          return v;
        });
        if(data.code!=null && String(data.code)!=='0')throw Error(data.msg || '业务码 '+data.code);
        const rows=data.data?.[spec.rows || 'items'];
        if(!Array.isArray(rows))throw Error('列表响应缺少候选项');
        if(current.signal.aborted)return;
        for(const row of rows){
          if(row?.[spec.id]==null || (spec.oauth && row.authType!=='oauth2_code'))continue;
          const id=String(row[spec.id]);
          const label=row[spec.label] || row.name;
          options.set(id,label && String(label)!==id ? label+' · '+id : id);
        }
        const total=data.data.totalCount ?? data.data.total;
        more=Boolean(pageKey) && rows.length>0 && (total!=null ? page*20<Number(total) : rows.length>=20);
        page++;
        displayOptions();
      }catch(err){
        if(current.signal.aborted)return;
        container.dataset.error='true';status.textContent=list.title+'查询失败：'+err.message+'。可重试或手填。';
      }finally{
        if(!current.signal.aborted){action.disabled=false;action.textContent=more?'加载更多':'刷新列表';}
      }
    }
    picker.onchange=()=>{
      if(!picker.value)return;
      input.value=picker.value;
      if(spec.source && source && !source.value)source.value=spec.source;
      input.dispatchEvent(new Event('input',{bubbles:true}));
    };
    input.addEventListener('input',()=>{picker.value=input.value;},{signal:lifecycle});
    if(spec.source && source)source.addEventListener('change',()=>{input.value='';load();},{signal:lifecycle});
    action.onclick=()=>load(more);
    lifecycle.addEventListener('abort',()=>{controller?.abort();container.remove();},{once:true});
    load();
  }
}
