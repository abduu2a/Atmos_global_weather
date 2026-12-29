'use strict';
(() => {
 const $ = id => document.getElementById(id);
 const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
 const integer = value => Number.isFinite(Number(value)) ? Math.round(Number(value)).toLocaleString('en-US') : '—';
 const fixed = (value, digits=1) => value !== null && value !== undefined && Number.isFinite(Number(value)) ? Number(value).toFixed(digits) : '—';
 const signed = value => Number.isFinite(Number(value)) ? `${Number(value)>0?'+':''}${fixed(value)}` : '—';
 const isNumber = value => value !== null && value !== undefined && Number.isFinite(Number(value));
 const state = {meta:null,rows:[],query:null,queryPage:0,pageSize:25,page:'world',overviewLoaded:false,spotlight:'',queryLoaded:false,forecastLoaded:false,sources:[],forecastKind:'local',querySerial:0,queryFilters:null,forecastSerial:0,liveSearchSerial:0,liveForecastSerial:0,countries:[],worldSearchSerial:0,worldForecastSerial:0,worldSelected:null,worldSaving:false,worldSaved:null};
 let toastTimer;
 const names = {world:'World weather',overview:'Database overview',query:'Federated query',forecasts:'Forecasts',sources:'Sources & recovery',guide:'Project guide'};
 function date(value) {
  if (value instanceof Date) return value;
  if (typeof value === 'number') return new Date(value < 1e12 ? value*1000 : value);
  const raw = String(value || '');
  return new Date(/^\d{4}-\d\d-\d\dT\d\d:\d\d(?::\d\d(?:\.\d+)?)?$/.test(raw) ? `${raw}Z` : raw);
 }
 function time(value, includeDate=false) {
  const d=date(value); if (!Number.isFinite(d.getTime())) return '—';
  return d.toLocaleString('en-GB',{timeZone:'UTC',...(includeDate?{day:'2-digit',month:'short'}:{}),hour:'2-digit',minute:'2-digit',hour12:false});
 }
 function fullTime(value) { const d=date(value); return Number.isFinite(d.getTime())?`${d.toISOString().slice(0,16).replace('T',' ')} UTC`:'—'; }
 function showError(id, message) { const el=$(id); el.textContent=message||''; el.hidden=!message; }
 function toast(message) { $('toast').textContent=message; $('toast').hidden=false; clearTimeout(toastTimer); toastTimer=setTimeout(()=>$('toast').hidden=true,5500); announce(message); }
 function announce(message) { $('announcer').textContent=message; }
 function busy(button, on, text) {
  if (!button) return;
  if(on) {if(!button.classList.contains('busy'))button.dataset.originalHtml=button.innerHTML;button.disabled=true;button.setAttribute('aria-busy','true');button.classList.add('busy');if(text)button.textContent=text;}
  else {if(button.dataset.originalHtml)button.innerHTML=button.dataset.originalHtml;button.disabled=false;button.removeAttribute('aria-busy');button.classList.remove('busy');}
 }
 async function api(path, options={}) {
  const ctrl=new AbortController();const timeout=setTimeout(()=>ctrl.abort(),35000);
  try {
   const response=await fetch(path,{...options,signal:ctrl.signal,headers:{Accept:'application/json',...(options.body?{'Content-Type':'application/json'}:{}),...options.headers}});
   const raw=await response.text();let data;
   try{data=raw?JSON.parse(raw):{};}catch{throw new Error(response.ok?'The server returned an unreadable response.':`Request failed (${response.status}). Please inspect the server terminal.`);}
   if(!response.ok)throw new Error(typeof data.error==='string'?data.error:typeof data.message==='string'?data.message:`Request failed (${response.status}).`);
   return data;
  }catch(error){if(error.name==='AbortError')throw new Error('The request timed out. Check source health and try again.');if(error instanceof TypeError)throw new Error('Cannot reach the server. Keep the Go application running, then refresh this page.');throw error;}
  finally{clearTimeout(timeout);}
 }
 function params(values) { const p=new URLSearchParams();Object.entries(values).forEach(([k,v])=>{if(v!==undefined&&v!==null&&v!=='')p.set(k,String(v));});return p.toString(); }
 function icon(name) {return `<svg class="icon" aria-hidden="true"><use href="#i-${esc(name)}"/></svg>`;}
 function updateClock() { $('utc-clock').textContent=`${new Date().toLocaleTimeString('en-GB',{timeZone:'UTC',hour:'2-digit',minute:'2-digit',hour12:false})} UTC`; }
 function utcInput(value) {return value?`${value.length===16?value+':00':value}Z`:'';}
 function originLabel(row) {return row?.is_synthetic===true?'Synthetic sample':row?.is_synthetic===false?'External import':'Origin not reported';}
 function originSummary(rows) {
  if(!rows.length)return 'No records returned';
  const synthetic=rows.filter(r=>r.is_synthetic===true).length,external=rows.filter(r=>r.is_synthetic===false).length,unknown=rows.length-synthetic-external;
  return [synthetic?`${integer(synthetic)} synthetic samples`:'',external?`${integer(external)} external imports`:'',unknown?`${integer(unknown)} records without origin`:''].filter(Boolean).join(' · ');
 }
 function updateDatasetContext(rows) {
  const dates=rows.map(r=>date(r.observed_at).getTime()).filter(Number.isFinite);
  $('dataset-window').textContent=dates.length?`Overview window: ${fullTime(Math.min(...dates))} – ${fullTime(Math.max(...dates))}`:'No records in the overview window';
  $('dataset-origin').textContent=originSummary(rows);
 }
 function countryName(city){return city?.country||city?.country_code||'';}
 function cityByID(id){return state.meta?.cities?.find(c=>String(c.id)===String(id)||c.name===id);}
 function sourceName(id){return state.meta?.sources?.find(s=>s.id===id)?.name||id||'Unknown source';}
 function normalizeCityOptions(select,cities,allLabel) {
  const previous=select.value;
  select.innerHTML=(allLabel?`<option value="">${esc(allLabel)}</option>`:'')+cities.map(c=>`<option value="${esc(c.id)}">${esc(c.name)}${allLabel?' · '+esc(c.country_code||c.country):''}${String(c.id).startsWith('geo-')?' · saved model history':''}</option>`).join('');
  if([...select.options].some(o=>o.value===previous))select.value=previous;
 }
 function populateMetadata() {
  const meta=state.meta;meta.cities=Array.isArray(meta.cities)?meta.cities:[];meta.sources=Array.isArray(meta.sources)?meta.sources:[];
  meta.cities.sort((a,b)=>String(a.name).localeCompare(String(b.name)));
  $('mode-badge').textContent=meta.mode==='distributed'?'DISTRIBUTED MODE':'LOCAL DEMO';
  $('mode-badge').className='badge badge-teal';
  $('data-note').textContent=meta.data_note||'Synthetic sample observations for the database demonstration. Live forecasts are available separately.';
  normalizeCityOptions($('spotlight-city'),meta.cities);
  normalizeCityOptions($('forecast-city'),meta.cities);
  const preferred=meta.cities.find(c=>String(c.name).toLowerCase()==='dire dawa')||meta.cities[0];
  if(!meta.cities.some(c=>String(c.id)===state.spotlight))state.spotlight=preferred?String(preferred.id):'';$('spotlight-city').value=state.spotlight;if(!$('forecast-city').value)$('forecast-city').value=state.spotlight;
  const continents=[...new Set(meta.cities.map(c=>c.continent).filter(Boolean))].sort();
  $('query-continent').innerHTML='<option value="">All continents</option>'+continents.map(c=>`<option value="${esc(c)}">${esc(c)}</option>`).join('');
  updateLocationFilters();renderMap();renderSchema();
 }
 function updateLocationFilters(resetCountry=false) {
  if(!state.meta)return;
  const continent=$('query-continent').value;const previousCountry=resetCountry?'':$('query-country').value;
  const cities=state.meta.cities.filter(c=>!continent||c.continent===continent);
  const countries=[...new Map(cities.map(c=>[c.country_code||c.country,c.country])).entries()].sort((a,b)=>String(a[1]).localeCompare(String(b[1])));
  $('query-country').innerHTML='<option value="">All countries</option>'+countries.map(([code,name])=>`<option value="${esc(code)}">${esc(name)}</option>`).join('');
  if(countries.some(([code])=>code===previousCountry))$('query-country').value=previousCountry;
  const country=$('query-country').value;
  normalizeCityOptions($('query-city'),cities.filter(c=>!country||(c.country_code||c.country)===country),'All cities');
 }
 function navigate() {
  const previousPage=state.page;const key=location.hash.replace(/^#/,'').split('?')[0];state.page=Object.hasOwn(names,key)?key:'world';
  if(previousPage==='query'&&state.page==='forecasts'&&$('query-until').value){$('forecast-until').value=$('query-until').value;state.forecastLoaded=false;}
  document.querySelectorAll('.page').forEach(el=>el.hidden=el.id!==`page-${state.page}`);
  document.querySelectorAll('.nav-link').forEach(el=>{const active=el.dataset.page===state.page;el.classList.toggle('active',active);if(active)el.setAttribute('aria-current','page');else el.removeAttribute('aria-current');});
  $('dataset-context').hidden=state.page==='world';
  $('data-note').textContent=state.page==='world'?'Worldwide weather is retrieved on demand. Search by country and place name, or enter coordinates.':state.meta?.data_note||'Stored records retain their source and data origin.';
  $('mode-badge').textContent=state.page==='world'?'WORLDWIDE WEATHER':state.meta?.mode==='distributed'?'DISTRIBUTED MODE':'LOCAL DATABASES';
  $('page-breadcrumb').textContent=names[state.page];document.title=`${names[state.page]} · Atmos Weather Database`;
  $('sidebar').classList.remove('open');$('mobile-menu').setAttribute('aria-expanded','false');
  if(state.meta){if(state.page==='overview'&&!state.overviewLoaded)refreshOverview();if(state.page==='query'&&!state.queryLoaded)runQuery();if(state.page==='forecasts'&&!state.forecastLoaded&&state.forecastKind==='local')loadForecast();if(state.page==='sources')loadSources();}
 }
 function latestByCity(rows) {
  const map=new Map();for(const row of rows){const key=String(row.city_id);const existing=map.get(key);if(!existing||date(row.observed_at)>date(existing.observed_at))map.set(key,row);}return map;
 }
 function sourceSucceeded(plan){return !plan.error&&!['error','failed','unavailable','skipped','pruned','circuit_open','offline'].includes(String(plan.status||'').toLowerCase());}
 async function refreshOverview(button) {
  busy(button,true,'Refreshing…');showError('global-error','');
  try{
   const [result,regional]=await Promise.allSettled([api('/api/query?hours=24&strategy=optimized'),api('/api/patterns?hours=24')]);
   if(result.status==='rejected')throw result.reason;
   state.overviewLoaded=true;const data=result.value;state.rows=Array.isArray(data.rows)?data.rows:[];updateDatasetContext(state.rows);
   const latest=latestByCity(state.rows),stats=data.stats||{};
   $('stat-cities').textContent=integer(latest.size);
   const countries=new Set([...latest.values()].map(r=>r.country_code||r.country)).size;
   const continents=new Set([...latest.values()].map(r=>r.continent)).size;
   $('stat-countries').textContent=`${countries} countries · ${continents} continents`;
   const plans=Array.isArray(data.plan)?data.plan:[];const responded=plans.filter(sourceSucceeded).length;
   $('stat-sources').textContent=plans.length?`${responded} / ${state.meta.sources.length}`:integer(stats.sources_queried);
   $('stat-source-note').textContent=stats.partial?'Partial result · inspect query warnings':'Independent source services';
   $('stat-rows').textContent=integer(stats.rows_returned??state.rows.length);
   $('stat-latency').innerHTML=`${fixed(stats.duration_ms,0)}<small>ms</small>`;
   $('stat-latency-note').textContent=`${integer(stats.rows_transferred)} rows transferred · ${integer(stats.conflicts_resolved||0)} duplicates resolved`;
   const generated=data.generated_at||new Date().toISOString();
   $('overview-updated').textContent=`Query completed ${fullTime(generated)}`;
   if(stats.partial||data.warnings?.length)showError('global-error',(data.warnings||['Some sources were unavailable; this is a partial result.']).join(' '));
   renderMap();renderSpotlight();
   if(regional.status==='fulfilled')renderRegions(regional.value.regions||[],regional.value.stats?.partial);else $('regional-table').innerHTML=`<div class="empty-state">Regional summaries are unavailable. ${esc(regional.reason?.message||'Try refreshing the network.')}</div>`;
   announce(`Global observations updated: ${latest.size} cities and ${state.rows.length} records.`);
  }catch(error){showError('global-error',error.message);}
  finally{busy(button,false);}
 }
 function renderMap() {
  if(!state.meta)return;
  const latest=latestByCity(state.rows);
  $('city-markers').innerHTML=state.meta.cities.filter(c=>isNumber(c.latitude)&&isNumber(c.longitude)).map(c=>{
   const x=(Number(c.longitude)+180)/360*1000,y=(90-Number(c.latitude))/180*500;
   const row=latest.get(String(c.id));const selected=String(c.id)===state.spotlight;
   return `<g class="map-marker${selected?' selected':''}${row?'':' no-data'}" transform="translate(${x.toFixed(2)} ${y.toFixed(2)})" data-city="${esc(c.id)}" tabindex="0" role="button" aria-label="${esc(c.name)}, ${esc(c.country)}${row?', '+fixed(row.temperature_c)+' degrees Celsius':', no observations in current result'}"><circle class="marker-halo" r="9"/><circle class="marker-dot" r="3.7"/><title>${esc(c.name)} · ${esc(c.country)}${row?' · '+fixed(row.temperature_c)+' °C':''}</title></g>`;
  }).join('');
  $('city-markers').querySelectorAll('[data-city]').forEach(marker=>{
   const choose=()=>{state.spotlight=marker.dataset.city;$('spotlight-city').value=state.spotlight;renderMap();renderSpotlight();$('map-tooltip').hidden=true;announce(`${cityByID(state.spotlight)?.name||'City'} selected.`);};
   marker.addEventListener('click',choose);marker.addEventListener('keydown',event=>{if(event.key==='Enter'||event.key===' '){event.preventDefault();choose();}});
   const show=()=>{const c=cityByID(marker.dataset.city),row=latest.get(String(marker.dataset.city));const rect=marker.getBoundingClientRect(),parent=$('world-map-wrap').getBoundingClientRect();const tooltip=$('map-tooltip');tooltip.innerHTML=`${esc(c?.name||'Station')}<small>${row?`${fixed(row.temperature_c)} °C · ${esc(c?.country||'')}`:'No observations in result'}</small>`;tooltip.hidden=false;tooltip.style.left=`${Math.max(80,Math.min(parent.width-80,rect.left-parent.left+rect.width/2))}px`;tooltip.style.top=`${Math.max(45,rect.top-parent.top-8)}px`;};
   marker.addEventListener('mouseenter',show);marker.addEventListener('focus',show);marker.addEventListener('mouseleave',()=>$('map-tooltip').hidden=true);marker.addEventListener('blur',()=>$('map-tooltip').hidden=true);
  });
 }
 function renderSpotlight() {
  const city=cityByID(state.spotlight);if(!city)return;
  const rows=state.rows.filter(r=>String(r.city_id)===state.spotlight).sort((a,b)=>date(a.observed_at)-date(b.observed_at));const row=rows.at(-1);
  $('spotlight-country').textContent=`${countryName(city)} · ${city.continent||''}`;
  $('spotlight-temperature').innerHTML=`${row?fixed(row.temperature_c):'—'}<span>°C</span>`;
  $('spotlight-humidity').textContent=row?`${fixed(row.humidity_pct,0)}%`:'—';
  $('spotlight-wind').textContent=row?`${fixed(row.wind_kmh)} km/h`:'—';
  $('spotlight-rain').textContent=row?`${fixed(row.precip_mm)} mm`:'—';
  $('spotlight-tag').textContent=row?originLabel(row):'No observations in current result';
  $('spotlight-source').textContent=row?`Source: ${sourceName(row.source_id)}`:'Source: unavailable';$('spotlight-source').title=row?.provenance||'';
  $('spotlight-time').textContent=row?`${time(row.observed_at,true)} UTC`:'—';
  $('history-title').textContent=`${city.name} · temperature history`;
  drawChart($('history-chart'),rows.map(r=>({time:r.observed_at,value:r.temperature_c})),{label:`Temperature observations in ${city.name}`,empty:'No observations returned for this city. Check source health or select another station.'});
 }
 function renderRegions(regions, partial=false) {
  const colors=['#4eaa93','#8cb3c1','#b4a6d1','#d5b076','#8daf83','#ce9997'];
  $('regional-table').innerHTML=regions.length?regions.map((r,i)=>`<div class="region-row"><div><span class="region-color" style="background:${colors[i%colors.length]}"></span><span><span class="region-label">${esc(r.continent)}</span><span class="region-cities">${integer(r.cities)} cities · ${r.data_origin==='external'?'external imports':'synthetic samples'}</span>${isNumber(r.predicted_mean_temperature_c)?`<span class="region-projection" title="Educational forecast from ${integer(r.forecast_cities)} cities; origin: ${esc(r.data_origin||'synthetic')}">Next 24 h model: ${fixed(r.predicted_mean_temperature_c)}°C</span>`:''}${isNumber(r.complete_cities)?`<span class="region-coverage">Complete 24 h: ${integer(r.complete_cities)}/${integer(r.cities)} cities</span>`:''}</span></div><span class="region-value" title="Observed mean over final stored 24 hours">${fixed(r.mean_temperature_c)}°</span><span class="region-trend" title="Change between complete 24-hour windows; ${integer(r.trend_cities??r.cities)} cities contribute">${isNumber(r.trend_c_per_day)&&r.trend_cities!==0?signed(r.trend_c_per_day)+'°/d':'—'}</span></div>`).join('')+(partial?'<div class="region-partial">Partial regional summary: one or more sources were unavailable.</div>':''):'<div class="empty-state">No regional data available.</div>';
 }
 function drawChart(container, rawPoints, options={}) {
  const points=rawPoints.filter(p=>isNumber(p.value)).map(p=>({...p,t:date(p.time).getTime(),value:Number(p.value)})).filter(p=>Number.isFinite(p.t)&&Number.isFinite(p.value)).sort((a,b)=>a.t-b.t);
  if(!points.length){container.innerHTML=`<div class="empty-state">${esc(options.empty||'No data is available to chart.')}</div>`;return;}
  const W=800,H=options.large?300:235,left=49,right=20,top=20,bottom=36,plotW=W-left-right,plotH=H-top-bottom;
  let min=Math.min(...points.map(p=>isNumber(p.low)?Number(p.low):p.value)),max=Math.max(...points.map(p=>isNumber(p.high)?Number(p.high):p.value));
  const margin=Math.max((max-min)*.18,1.3);min-=margin;max+=margin;
  const start=points[0].t,end=points.at(-1).t,startEnd=Math.max(3600000,end-start);
  const X=t=>left+(t-start)/startEnd*plotW,Y=value=>top+(max-value)/(max-min)*plotH;
  const path=points.map((p,i)=>`${i?'L':'M'}${X(p.t).toFixed(2)},${Y(p.value).toFixed(2)}`).join(' ');
  const area=`${path} L${X(points.at(-1).t).toFixed(2)},${top+plotH} L${X(points[0].t).toFixed(2)},${top+plotH} Z`;
  const ranged=points.every(p=>isNumber(p.low)&&isNumber(p.high));
  const band=ranged?points.map((p,i)=>`${i?'L':'M'}${X(p.t).toFixed(2)},${Y(Number(p.high)).toFixed(2)}`).join(' ')+' '+[...points].reverse().map(p=>`L${X(p.t).toFixed(2)},${Y(Number(p.low)).toFixed(2)}`).join(' ')+' Z':'';
  const grid=Array.from({length:5},(_,i)=>{const v=min+(max-min)*i/4,y=Y(v);return `<line class="chart-grid" x1="${left}" y1="${y}" x2="${W-right}" y2="${y}"/><text class="chart-axis" x="${left-10}" y="${y+3}" text-anchor="end">${fixed(v,0)}°</text>`;}).join('');
  const ticks=[...new Set(Array.from({length:5},(_,i)=>Math.round((points.length-1)*i/4)))].map(i=>{const p=points[i];return `<text class="chart-axis" x="${X(p.t)}" y="${H-13}" text-anchor="${i===0?'start':i===points.length-1?'end':'middle'}">${esc(time(p.time))}</text>`;}).join('');
  const circles=points.filter((_,i)=>points.length<50||i%Math.ceil(points.length/30)===0).map(p=>`<circle class="chart-point" cx="${X(p.t)}" cy="${Y(p.value)}" r="${points.length>40?1.4:2.1}"><title>${esc(fullTime(p.time))}: ${fixed(p.value)} °C</title></circle>`).join('');
  container.innerHTML=`<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="${esc(options.label||'Temperature chart in degrees Celsius, times in UTC')}"><title>${esc(options.label||'Temperature chart')}</title><desc>${points.length} data points. Minimum ${fixed(Math.min(...points.map(p=>p.value)))} degrees Celsius, maximum ${fixed(Math.max(...points.map(p=>p.value)))} degrees Celsius. Times are UTC.</desc>${grid}<path class="chart-area" d="${area}"/>${band?`<path class="chart-band" d="${band}"/>`:''}<path class="chart-line" d="${path}"/>${circles}${ticks}</svg>`;
 }
 function queryParams() {return {city:$('query-city').value,country:$('query-country').value,continent:$('query-continent').value,hours:$('query-hours').value,strategy:$('query-strategy').value,since:utcInput($('query-since').value),until:utcInput($('query-until').value)};}
 async function runQuery(event) {
  event?.preventDefault?.();const serial=++state.querySerial;const button=$('run-query-button');busy(button,true,'Querying…');showError('query-warning','');
  const values=queryParams();
  try{
   const result=await api(`/api/query?${params(values)}`);if(serial!==state.querySerial)return;
   state.query={...result,rows:Array.isArray(result.rows)?result.rows:[]};state.queryFilters={...values};state.queryPage=0;state.queryLoaded=true;
   $('query-export').href=`/api/export.csv?${params(values)}`;$('query-export').setAttribute('aria-disabled','false');$('query-export').title='Exports the filters of the last successful query';
   $('query-origin').textContent=originSummary(state.query.rows);$('query-origin').hidden=false;
   const stats=result.stats||{};
   $('query-result-count').textContent=integer(stats.rows_returned??state.query.rows.length);
   $('query-result-meta').textContent=`${fixed(stats.duration_ms,1)} ms · ${integer(stats.rows_transferred)} transferred · ${integer(stats.conflicts_resolved||0)} duplicates resolved`;
   const warnings=Array.isArray(result.warnings)?result.warnings:[];
   if(warnings.length||stats.partial)showError('query-warning',warnings.join(' ')||'A source could not respond. These results are partial; inspect the execution plan.');
   renderQueryTable();renderPlan(result.plan||[]);
   announce(`Query complete. ${state.query.rows.length} observations returned${stats.partial?', partial results':''}.`);
  }catch(error){if(serial===state.querySerial){showError('query-warning',error.message);$('query-result-meta').textContent='Query failed; any previous results remain below.';}}
  finally{if(serial===state.querySerial)busy(button,false);}
 }
 function renderQueryTable() {
  const rows=state.query?.rows||[],total=rows.length,start=state.queryPage*state.pageSize,page=rows.slice(start,start+state.pageSize);
  $('query-table-body').innerHTML=page.length?page.map(r=>`<tr><td class="table-city"><strong>${esc(r.city)}</strong><span>${esc(r.country)} · ${esc(r.country_code||'')}</span></td><td>${esc(time(r.observed_at,true))}</td><td><strong>${fixed(r.temperature_c)} °C</strong></td><td>${fixed(r.humidity_pct,0)}%</td><td>${fixed(r.wind_kmh)} km/h</td><td>${fixed(r.precip_mm)} mm</td><td class="source-provenance"><span class="badge badge-neutral">${esc(r.source_id)}</span><span class="data-origin-label${r.is_synthetic===false?' external':''}">${esc(originLabel(r))}</span>${r.provenance?`<details><summary>Provenance</summary><p>${esc(r.provenance)}</p></details>`:''}</td></tr>`).join(''):'<tr><td colspan="7" class="table-empty">No observations match these filters. Try a wider location or time range.</td></tr>';
  $('query-pagination-info').textContent=total?`Showing ${integer(start+1)}–${integer(Math.min(start+state.pageSize,total))} of ${integer(total)} observations`:'0 observations';
  $('page-previous').disabled=state.queryPage===0;$('page-next').disabled=start+state.pageSize>=total;
 }
 function statusBadge(status,error,cacheHit,cacheStale) {
  let label=status||'unknown',kind='neutral';
  if(cacheStale){label='stale fallback';kind='amber';}
  else if(cacheHit){label='cached';kind='amber';}
  else if(error||['failed','error','offline','unavailable','circuit_open','simulated-down','database-unavailable'].includes(status))kind='red';
  else if(['ok','success','healthy','online','fresh','recovered','available'].includes(status))kind='teal';
  else if(['partial','stale','degraded'].includes(status))kind='amber';
  return `<span class="badge badge-${kind}">${esc(String(label).replaceAll('_',' ').toUpperCase())}</span>`;
 }
 function renderPlan(plans) {
  $('execution-plan').innerHTML=plans.length?`<div class="execution-plan-list">${plans.map(p=>`<div class="plan-row"><div class="source-icon">${icon('server')}</div><div class="plan-main"><div class="plan-source">${esc(sourceName(p.source_id))}</div><div class="plan-engine">${esc(p.engine||'Source wrapper')} · ${esc(p.source_id)}</div>${p.pushed_predicates?`<div class="plan-predicates">Pushed filters: ${esc(Array.isArray(p.pushed_predicates)?p.pushed_predicates.join(', '):p.pushed_predicates)}</div>`:''}${p.error?`<div class="plan-error">${esc(p.error)}</div>`:''}</div><div class="plan-metrics"><div>${integer(p.rows??p.rows_returned??0)}<small>rows transferred</small></div><div>${fixed((p.bytes??0)/1024,1)} KB<small>response size</small></div><div>${fixed(p.duration_ms,1)} ms<small>source time</small></div>${statusBadge(p.status,p.error,p.cache_hit,p.cache_stale)}</div>${p.sql?`<details class="plan-sql"><summary>Inspect source SQL · ${integer(p.attempts??1)} attempt(s) · ${integer(p.rejected??0)} rejected rows${p.cache_hit?' · cache age '+fixed(p.cache_age_seconds,0)+' s':''}</summary><pre><code>${esc(p.sql)}</code></pre></details>`:''}</div>`).join('')}</div>`:'<div class="empty-state">No source execution details were returned.</div>';
 }
 async function exportCSV(event) {
  event.preventDefault();const button=$('query-export');if(button.dataset.exporting==='true')return;
  if(!state.queryFilters){showError('query-warning','Run a successful query before exporting its filters.');return;}
  button.dataset.exporting='true';busy(button,true,'Exporting…');showError('query-warning','');
  const ctrl=new AbortController(),timeout=setTimeout(()=>ctrl.abort(),35000);
  try {
   const response=await fetch(`/api/export.csv?${params(state.queryFilters)}`,{signal:ctrl.signal});
   if(!response.ok){let error;try{error=await response.json();}catch{}throw new Error(error?.error||`Export failed (${response.status}).`);}
   const blob=await response.blob(),objectURL=URL.createObjectURL(blob),link=document.createElement('a');
   link.href=objectURL;link.download='weather-observations.csv';document.body.appendChild(link);link.click();link.remove();setTimeout(()=>URL.revokeObjectURL(objectURL),10000);
   toast('CSV exported using the displayed result filters, with units, origin, and provenance.');
  }catch(error){showError('query-warning',error.name==='AbortError'?'CSV export timed out. Check sources and retry.':error.message);}
  finally{clearTimeout(timeout);button.dataset.exporting='false';busy(button,false);}
 }
 async function runBenchmark() {
  const button=$('benchmark-button');busy(button,true,'Comparing…');showError('query-warning','');$('benchmark-panel').hidden=false;$('benchmark-content').innerHTML='<div class="empty-state">Running both execution plans with the same filters…</div>';$('benchmark-equivalence').textContent='RUNNING';$('benchmark-equivalence').className='badge badge-neutral';
  try{
   const values=queryParams();delete values.strategy;const result=await api(`/api/benchmark?${params(values)}`);
   const naive=result.naive?.stats||{},optimized=result.optimized?.stats||{},maximum=Math.max(Number(naive.duration_ms)||0,Number(optimized.duration_ms)||0,1);
   $('benchmark-equivalence').textContent=result.same_results?'RESULTS MATCH':'RESULTS DIFFER';$('benchmark-equivalence').className=`badge badge-${result.same_results?'teal':'amber'}`;
   const card=(title,stats,optimized=false)=>`<div class="benchmark-result${optimized?' optimized':''}"><h3>${title}</h3><div class="benchmark-numbers"><div><strong>${fixed(stats.duration_ms,1)}<small>ms</small></strong><span>Execution time</span></div><div><strong>${integer(stats.rows_transferred)}</strong><span>Rows transferred</span></div></div><div class="benchmark-bar"><div style="width:${Math.max(0,Math.min(100,(Number(stats.duration_ms)||0)/maximum*100))}%"></div></div></div>`;
   $('benchmark-content').innerHTML=`<div class="benchmark-content"><div class="benchmark-grid">${card('Basic · sequential, filter centrally',naive)}${card('Optimized · source pruning + pushdown',optimized,true)}</div><div class="benchmark-summary"><span><strong>${fixed(result.speedup,2)}×</strong> measured speed ratio</span><span><strong>${fixed(result.transfer_reduction_pct,1)}%</strong> fewer transferred bytes</span></div><p class="benchmark-note">${esc(result.note||'Timings vary with query selectivity, source latency, system load, and storage caches. A ratio below 1 means the basic plan was faster in this run.')}</p></div>`;
   announce(result.same_results?'Benchmark complete. Both plans returned the same results.':'Benchmark complete. Results differed; inspect source availability.');
  }catch(error){$('benchmark-content').innerHTML=`<div class="empty-state">${esc(error.message)}</div>`;$('benchmark-equivalence').textContent='FAILED';$('benchmark-equivalence').className='badge badge-red';}
  finally{busy(button,false);}
 }
 async function loadForecast(event) {
  event?.preventDefault?.();if(!$('forecast-city').value)return;const serial=++state.forecastSerial;const button=$('forecast-button');busy(button,true,'Calculating…');showError('forecast-error','');$('forecast-output').hidden=true;
  try{
   const selectedCity=$('forecast-city').value;const result=await api(`/api/forecast?${params({city:selectedCity,hours:$('forecast-hours').value,until:utcInput($('forecast-until').value)})}`);if(serial!==state.forecastSerial)return;const city=result.city||cityByID(selectedCity)||{};
   $('forecast-output').hidden=false;state.forecastLoaded=true;
   $('forecast-location').textContent=city.name||'Selected city';$('forecast-country').textContent=countryName(city);
   $('forecast-history-points').textContent=integer(result.metrics?.history_points);
   const imported=result.data_origin==='external'||(Array.isArray(result.history)&&result.history.length>0&&result.history.every(row=>row.is_synthetic===false));
   $('forecast-origin').textContent=imported?'External imported records':'Synthetic sample records';$('forecast-holdout-note').textContent=`Final ${integer(result.metrics?.holdout_hours??24)} history hours held out`;
   $('forecast-kind-badge').textContent=imported?'EDUCATIONAL · IMPORTED DATA':'EDUCATIONAL · SYNTHETIC DATA';
   $('forecast-data-notice').textContent=`This educational model uses ${imported?'externally imported':'synthetic sample'} history. Its predictions are not validated for operational weather decisions. Stored history ends ${fullTime(result.data_end)}.`;
   $('forecast-mae').innerHTML=`${fixed(result.metrics?.backtest_mae_c,2)}<small>°C</small>`;
   $('forecast-trend').innerHTML=`${signed(result.trend_c_per_day)}<small>°C/d</small>`;
   $('forecast-method').textContent=result.method||'Educational time-series model';$('forecast-note').textContent=result.note||'';
   drawChart($('forecast-chart'),(result.points||[]).map(p=>({time:p.time,value:p.temperature_c,low:p.low_c,high:p.high_c})),{large:true,label:`Educational temperature prediction for ${city.name||'selected city'}. Shaded model range is not calibrated.`});
   announce(`Educational forecast generated for ${city.name||'selected city'}.`);
  }catch(error){if(serial===state.forecastSerial)showError('forecast-error',error.message);}
  finally{if(serial===state.forecastSerial)busy(button,false);}
 }
 function setForecastKind(kind) {
  state.forecastKind=kind;
  $('local-forecast-panel').hidden=kind!=='local';$('live-forecast-panel').hidden=kind!=='live';
  for(const [id,value]of [['tab-local','local'],['tab-live','live']]){$(id).classList.toggle('active',kind===value);$(id).setAttribute('aria-pressed',String(kind===value));}
 }
 async function searchLive(event) {
  event.preventDefault();const q=$('live-search').value.trim();if(q.length<2)return;const serial=++state.liveSearchSerial;state.liveForecastSerial++;$('live-weather-output').hidden=true;const button=$('live-search-button');busy(button,true,'Searching…');showError('live-error','');$('live-search-results').innerHTML='';
  try{
   const data=await api(`/api/live/search?${params({q})}`);if(serial!==state.liveSearchSerial)return;const results=Array.isArray(data.results)?data.results:[];
   if(!results.length){$('live-search-results').innerHTML='<div class="empty-state">No matching cities. Try a nearby city or a different spelling.</div>';return;}
   results.forEach(location=>{const button=document.createElement('button');button.className='location-result';button.type='button';button.innerHTML=`<strong>${esc(location.name)}</strong><span>${esc(location.country||location.country_code||'')} ${location.admin1?'· '+esc(location.admin1):''}</span><span>${fixed(location.latitude,2)}°, ${fixed(location.longitude,2)}°</span>`;button.addEventListener('click',()=>loadLiveForecast(location,button));$('live-search-results').appendChild(button);});
   announce(`${results.length} locations found.`);
  }catch(error){if(serial===state.liveSearchSerial)showError('live-error',error.message);}
  finally{if(serial===state.liveSearchSerial)busy(button,false);}
 }
 async function loadLiveForecast(location,button) {
  const serial=++state.liveForecastSerial;busy(button,true,'Loading forecast…');showError('live-error','');$('live-weather-output').hidden=true;
  try{
   const result=await api(`/api/live/forecast?${params({latitude:location.latitude,longitude:location.longitude})}`);if(serial!==state.liveForecastSerial)return;const hourly=result.hourly||{};const times=Array.isArray(hourly.time)?hourly.time:[];
   const all=times.map((t,i)=>({time:t,value:hourly.temperature_2m?.[i],rain:hourly.precipitation_probability?.[i],wind:hourly.wind_speed_10m?.[i]}));
   const now=Date.now()-3600000;let points=all.filter(p=>date(p.time).getTime()>=now).slice(0,48);if(!points.length)points=all.slice(0,48);
   $('live-location-title').textContent=`${location.name} · ${location.country||location.country_code||''}`;
   $('live-location-subtitle').textContent=`${result.provider||'Open-Meteo'} forecast · next available 48 hours · times in UTC`;
   $('live-weather-output').hidden=false;
   drawChart($('live-chart'),points,{large:true,label:`Provider temperature forecast for ${location.name}, UTC`});
   $('live-weather-table').innerHTML=points.filter((_,i)=>i%3===0).map(p=>`<tr><td>${esc(time(p.time,true))}</td><td><strong>${fixed(p.value)} °C</strong></td><td>${isNumber(p.rain)?fixed(p.rain,0)+'%':'—'}</td><td>${isNumber(p.wind)?fixed(p.wind)+' km/h':'—'}</td></tr>`).join('');
   const attribution=document.createElement('span');attribution.textContent=result.attribution?`${result.attribution} · `:'';
   $('live-attribution').replaceChildren(attribution);const link=document.createElement('a');link.href='https://open-meteo.com/';link.target='_blank';link.rel='noopener noreferrer';link.textContent='Weather data by Open-Meteo.com';$('live-attribution').appendChild(link);
   announce(`External forecast loaded for ${location.name}.`);
  }catch(error){if(serial===state.liveForecastSerial)showError('live-error',error.message);}
  finally{busy(button,false);}
 }

 function weatherCondition(code) {
  if(!isNumber(code))return {label:'Conditions not available',symbol:'cloud'};
  const n=Number(code);
  if(n===0)return {label:'Clear sky',symbol:'sun'};
  if(n===1)return {label:'Mainly clear',symbol:'sun'};
  if(n===2)return {label:'Partly cloudy',symbol:'cloud'};
  if(n===3)return {label:'Overcast',symbol:'cloud'};
  if([45,48].includes(n))return {label:'Fog',symbol:'cloud'};
  if([51,53,55].includes(n))return {label:'Drizzle',symbol:'rain'};
  if([56,57,66,67].includes(n))return {label:'Freezing precipitation',symbol:'rain'};
  if([61,63,65].includes(n))return {label:'Rain',symbol:'rain'};
  if([71,73,75,77].includes(n))return {label:'Snow',symbol:'snow'};
  if([80,81,82].includes(n))return {label:'Rain showers',symbol:'rain'};
  if([85,86].includes(n))return {label:'Snow showers',symbol:'snow'};
  if([95,96,99].includes(n))return {label:'Thunderstorm',symbol:'storm'};
  return {label:`Weather code ${n}`,symbol:'cloud'};
 }
 function withUnit(value,unit,decimals=1){return isNumber(value)?`${fixed(value,decimals)} ${unit}`:'—';}
 function worldCountryHint() {
  const selected=state.countries.find(c=>c.code===$('world-country').value);
  $('world-search-hint').textContent=selected?`Search for a city or place in ${selected.name}.`:'Choose a country to narrow the search, or search worldwide.';
 }
 async function loadWorldCountries() {
  showError('world-country-error','');$('world-retry-countries').hidden=true;
  try {
   const data=await api('/api/countries');state.countries=Array.isArray(data.countries)?data.countries:[];
   const previous=$('world-country').value;
   $('world-country').innerHTML='<option value="">All countries and territories</option>'+[...state.countries].sort((a,b)=>String(a.name).localeCompare(String(b.name))).map(c=>`<option value="${esc(c.code)}">${esc(c.name)}</option>`).join('');
   if(state.countries.some(c=>c.code===previous))$('world-country').value=previous;
   $('world-country-count').textContent=integer(state.countries.length);worldCountryHint();
  }catch(error){showError('world-country-error',`The country list could not load. Worldwide name search and coordinates are still available. ${error.message}`);$('world-retry-countries').hidden=false;}
 }
 function resetWorldResults() {
  state.worldSearchSerial++;busy($('world-search-button'),false);$('world-search-results').replaceChildren();$('world-results-heading').hidden=true;showError('world-error','');worldCountryHint();
 }
 async function searchWorld(event) {
  event?.preventDefault?.();const q=$('world-city-search').value.trim();
  if(q.length<2){showError('world-error','Enter at least two characters for a city or place name.');return;}
  const serial=++state.worldSearchSerial,button=$('world-search-button');busy(button,true,'Searching…');showError('world-error','');$('world-search-results').replaceChildren();$('world-results-heading').hidden=true;
  try {
   const data=await api(`/api/live/search?${params({q,country:$('world-country').value,count:25})}`);
   if(serial!==state.worldSearchSerial)return;
   const locations=Array.isArray(data.results)?data.results:[];
   $('world-results-heading').hidden=false;$('world-result-count').textContent=integer(locations.length);
   $('world-results-note').textContent=locations.length>=25?'Showing up to 25 matches. Refine the name or country for other places.':'Choose the matching city and region.';
   if(!locations.length){$('world-search-results').innerHTML='<div class="panel empty-state">No matching place was found. Try another spelling, remove the country filter, or enter coordinates.</div>';return;}
   for(const place of locations){
    const button=document.createElement('button');button.type='button';button.className='world-location-result';button.dataset.worldLocation=String(place.id);button.setAttribute('aria-pressed','false');
    button.innerHTML=`<span class="world-result-icon">${icon('globe')}</span><span class="world-result-text"><strong>${esc(place.name||'Unnamed place')}</strong><span>${esc([place.admin1,place.country||place.country_code].filter(Boolean).join(' · '))}</span><small>${fixed(place.latitude,3)}°, ${fixed(place.longitude,3)}°${isNumber(place.population)&&Number(place.population)>0?' · population '+integer(place.population):''}</small></span>${icon('arrow')}`;
    button.addEventListener('click',()=>loadWorldWeather(place));$('world-search-results').appendChild(button);
   }
   announce(`${locations.length} matching places. Choose a location to retrieve weather.`);
  }catch(error){if(serial===state.worldSearchSerial)showError('world-error',error.message);}
  finally{if(serial===state.worldSearchSerial)busy(button,false);}
 }
 function dailyDate(value,index) {
  const d=date(`${String(value).slice(0,10)}T12:00:00Z`);
  if(!Number.isFinite(d.getTime()))return {day:'—',date:'—'};
  const today=new Date().toISOString().slice(0,10);
  return {day:String(value).slice(0,10)===today?'Today':d.toLocaleDateString('en-GB',{weekday:'short',timeZone:'UTC'}),date:d.toLocaleDateString('en-GB',{day:'numeric',month:'short',timeZone:'UTC'})};
 }
 function renderWorldWeather(result,place) {
  const current=result.current||{},condition=weatherCondition(current.weather_code),hourly=result.hourly||{},daily=result.daily||{};
  $('world-location-title').textContent=place.name||'Coordinate location';
  $('world-location-details').textContent=[place.admin1,place.country||place.country_code,`${fixed(place.latitude,4)}°, ${fixed(place.longitude,4)}°`].filter(Boolean).join(' · ');
  $('world-temperature').textContent=withUnit(current.temperature_2m,'°C');$('world-condition').textContent=condition.label;$('world-condition-icon').setAttribute('href',`#i-${condition.symbol}`);
  $('world-current-time').textContent=current.time?`Conditions for ${fullTime(current.time)}`:'Current conditions were not returned by the provider';
  $('world-feels-like').textContent=`Feels like ${withUnit(current.apparent_temperature,'°C')}`;
  $('world-humidity').textContent=withUnit(current.relative_humidity_2m,'%',0);$('world-wind').textContent=withUnit(current.wind_speed_10m,'km/h');$('world-precipitation').textContent=withUnit(current.precipitation,'mm');
  $('world-location-zone').textContent=place.timezone?`Location: ${place.timezone}`:'Weather timestamps are shown in UTC';
  const days=Array.isArray(daily.time)?daily.time.slice(0,7):[];
  $('world-daily-cards').innerHTML=days.length?days.map((day,i)=>{
   const label=dailyDate(day,i),condition=weatherCondition(daily.weather_code?.[i]);
   return `<div class="world-day-card"><strong>${esc(label.day)}</strong><span class="world-day-date">${esc(label.date)}</span>${icon(condition.symbol)}<span class="world-day-condition">${esc(condition.label)}</span><div class="world-day-temperature"><strong title="Daily maximum">${withUnit(daily.temperature_2m_max?.[i],'°',0)}</strong><span title="Daily minimum">${withUnit(daily.temperature_2m_min?.[i],'°',0)}</span></div><span class="world-day-rain" title="Maximum daily probability of precipitation">Rain ${withUnit(daily.precipitation_probability_max?.[i],'%',0)}</span><span class="world-day-amount" title="Daily precipitation total">${withUnit(daily.precipitation_sum?.[i],'mm')} total</span></div>`;
  }).join(''):'<div class="empty-state">Daily forecasts were not returned by the provider.</div>';
  const all=(Array.isArray(hourly.time)?hourly.time:[]).map((stamp,i)=>({time:stamp,value:hourly.temperature_2m?.[i],rain:hourly.precipitation_probability?.[i],wind:hourly.wind_speed_10m?.[i]}));
  const anchor=current.time?date(current.time).getTime():Date.now();let points=all.filter(p=>date(p.time).getTime()>=anchor-3600000).slice(0,48);
  if(!points.length)points=all.slice(0,48);
  $('world-hourly-count').textContent=`${integer(points.length)} hourly timestamps`;
  drawChart($('world-chart'),points,{large:true,label:`Provider temperature forecast for ${place.name||'coordinate location'}, UTC`});
  $('world-hourly-table').innerHTML=points.length?points.map(p=>`<tr><td>${esc(time(p.time,true))}</td><td><strong>${withUnit(p.value,'°C')}</strong></td><td>${withUnit(p.rain,'%',0)}</td><td>${withUnit(p.wind,'km/h')}</td></tr>`).join(''):'<tr><td colspan="4" class="table-empty">No hourly data was returned.</td></tr>';
  $('world-data-note').textContent=result.note||'External weather model data from Open-Meteo. Provider availability and coverage apply. Responses may be cached for up to 15 minutes.';
  const fetched=result.fetched_at||result.retrieved_at;
  $('world-fetch-time').textContent=fetched?`Provider data fetched ${fullTime(fetched)}${result.cache_expires_at?' · cache expires '+fullTime(result.cache_expires_at):''}`:`Received by your browser ${fullTime(new Date())} · provider data may be cached for up to 15 minutes`;
  const named=isNumber(place.id)&&Number(place.id)>0;
  $('world-save-button').disabled=!named||state.worldSaving;
  $('world-save-description').textContent=named?'Retrieve available recent hourly model data, store it in the responsible regional database, and query it through the federation. Provider origin and download time stay attached to the records.':'This coordinate lookup can display weather anywhere supported by the provider. To save a city’s history, select its identified place from the name-search results.';
  $('world-save-feedback').hidden=true;$('world-open-saved').hidden=true;
  $('world-weather-output').hidden=false;$('world-welcome').hidden=true;
 }
 async function loadWorldWeather(place) {
  if(!isNumber(place.latitude)||!isNumber(place.longitude)||Number(place.latitude)<-90||Number(place.latitude)>90||Number(place.longitude)<-180||Number(place.longitude)>180){showError('world-error','Enter valid latitude (−90 to 90) and longitude (−180 to 180).');return;}
  const serial=++state.worldForecastSerial;state.worldSelected={...place};state.worldSaved=null;
  $('world-weather-output').hidden=true;$('world-welcome').hidden=true;$('world-loading').hidden=false;$('world-loading-place').textContent=place.name||'your coordinate location';$('world-retry-weather').hidden=true;showError('world-error','');
  document.querySelectorAll('[data-world-location]').forEach(el=>el.setAttribute('aria-pressed',String(String(el.dataset.worldLocation)===String(place.id))));
  try {
   const result=await api(`/api/live/forecast?${params({latitude:place.latitude,longitude:place.longitude})}`);
   if(serial!==state.worldForecastSerial)return;
   renderWorldWeather(result,place);announce(`Weather loaded for ${place.name||'your coordinate location'}.`);
  }catch(error){if(serial===state.worldForecastSerial){showError('world-error',error.message);$('world-retry-weather').hidden=false;}}
  finally{if(serial===state.worldForecastSerial)$('world-loading').hidden=true;}
 }
 function loadWorldCoordinates(event) {
  event.preventDefault();const latitude=$('world-latitude').value.trim(),longitude=$('world-longitude').value.trim();
  if(latitude===''||longitude===''){showError('world-error','Enter both latitude and longitude.');return;}
  loadWorldWeather({name:'Coordinate location',latitude:Number(latitude),longitude:Number(longitude)});
 }
 async function saveWorldHistory() {
  const place=state.worldSelected;if(!place||!isNumber(place.id)||Number(place.id)<=0||state.worldSaving)return;
  state.worldSaving=true;const button=$('world-save-button');busy(button,true,'Saving model history…');$('world-save-feedback').hidden=true;
  try {
   const result=await api('/api/world/save',{method:'POST',body:JSON.stringify({location_id:Number(place.id)})});
   const city=result.city||{id:`geo-${place.id}`,name:place.name,country:place.country,country_code:place.country_code,latitude:place.latitude,longitude:place.longitude};
   let refreshNote='';
   try{state.meta=await api('/api/meta');populateMetadata();navigate();}
   catch(error){refreshNote=' Saved successfully, but the database location list could not refresh. Reload the page to update it.';}
   state.queryLoaded=false;state.forecastLoaded=false;state.overviewLoaded=false;
   const savedRows=result.rows_saved??result.inserted??result.rows_imported;
   const description=`Saved ${isNumber(savedRows)?integer(savedRows)+' hourly records for ':''}${city.name} in ${sourceName(result.source_id)}. ${result.note||'The records are external weather model history with provider provenance.'}${refreshNote}`;
   if(String(state.worldSelected?.id)===String(place.id)){
    state.worldSaved={city,latest:result.latest_observed_at};$('world-save-feedback').textContent=description;$('world-save-feedback').hidden=false;$('world-open-saved').hidden=false;
   }
   toast(`${city.name}: model history saved to the regional database.`);
   loadSources();
  }catch(error){if(String(state.worldSelected?.id)===String(place.id)){$('world-save-feedback').textContent=`Could not save history. ${error.message}`;$('world-save-feedback').hidden=false;}}
  finally{state.worldSaving=false;busy(button,false);button.disabled=!isNumber(state.worldSelected?.id)||Number(state.worldSelected?.id)<=0;}
 }
 function openWorldSaved() {
  const saved=state.worldSaved;if(!saved)return;const city=saved.city;
  if(!state.meta?.cities?.some(c=>String(c.id)===String(city.id))){toast('Reload the page to update saved locations, then open Federated query.');return;}
  $('query-continent').value=city.continent||'';updateLocationFilters(true);$('query-country').value=city.country_code||'';updateLocationFilters();$('query-city').value=city.id;$('query-hours').value='72';$('query-strategy').value='optimized';
  $('query-since').value='';$('query-until').value='';
  if(saved.latest&&Number.isFinite(date(saved.latest).getTime()))$('query-until').value=date(saved.latest).toISOString().slice(0,16);
  $('forecast-city').value=city.id;$('forecast-until').value='';state.forecastLoaded=false;state.queryLoaded=false;location.hash='query';
 }

 async function loadSources(button) {
  busy(button,true,'Checking…');showError('sources-error','');
  try{
   const result=await api('/api/sources');state.sources=Array.isArray(result.sources)?result.sources:[];
   const enabled=result.admin_enabled??state.meta?.admin_enabled??false;
   $('admin-mode-label').textContent=enabled?'DEMO CONTROLS ENABLED':'READ-ONLY SOURCE HEALTH';$('admin-mode-label').className=`badge badge-${enabled?'teal':'neutral'}`;
   const healthy=state.sources.filter(s=>!s.failure_enabled&&!['offline','failed','error','unavailable','degraded','open','simulated-down','database-unavailable'].includes(s.status)&&!s.last_error).length;
   $('network-status').textContent=`${healthy} of ${state.sources.length} sources available`;$('network-dot').className=`status-dot${healthy===state.sources.length?'':healthy?' warning':' error'}`;
   $('sources-grid').innerHTML=state.sources.map(s=>{
    const status=s.failure_enabled?'simulated failure':s.status||'unknown';
    return `<article class="panel source-card"><div class="source-card-heading"><div class="source-icon">${icon('server')}</div>${statusBadge(status,s.last_error||s.failure_enabled)}</div><h2>${esc(s.name||sourceName(s.id))}</h2><div class="source-id">${esc(s.id)}</div><div class="source-details"><div class="source-detail"><span>Database</span><span>${esc(s.engine||'—')}</span></div><div class="source-detail"><span>Health latency</span><span>${fixed(s.latency_ms,1)} ms</span></div><div class="source-detail"><span>Circuit state</span><span>${esc(s.circuit_state||'—')}</span></div><div class="source-detail"><span>Failure simulation</span><span>${s.failure_enabled?'Enabled':'Off'}</span></div>${s.data_kind?`<div class="source-detail"><span>Data origin</span><span>${esc(s.data_kind)}</span></div>`:''}${s.latest_observed_at?`<div class="source-detail"><span>Stored through</span><span>${esc(fullTime(s.latest_observed_at))}</span></div>`:''}</div>${s.last_error?`<div class="source-error">${esc(s.last_error)}</div>`:''}<button class="button ${s.failure_enabled?'button-primary':'button-danger'}" data-source-action="${esc(s.id)}" data-enabled="${!s.failure_enabled}" ${enabled?'':'disabled'}>${s.failure_enabled?'Restore source':'Simulate failure'}</button></article>`;
   }).join('')||'<div class="panel empty-state">No sources are configured.</div>';
   $('sources-grid').querySelectorAll('[data-source-action]').forEach(button=>button.addEventListener('click',()=>setFailure(button.dataset.sourceAction,button.dataset.enabled==='true',button)));
  }catch(error){showError('sources-error',error.message);$('network-status').textContent='Source status unavailable';$('network-dot').className='status-dot error';}
  finally{busy(button,false);}
 }
 async function setFailure(id,enabled,button) {
  busy(button,true,enabled?'Pausing…':'Restoring…');showError('sources-error','');
  try{await api(`/api/sources/${encodeURIComponent(id)}/failure`,{method:'POST',body:JSON.stringify({enabled})});toast(enabled?`${sourceName(id)} is simulating failure. Run a query to inspect partial results.`:`${sourceName(id)} restored. Retry after any circuit cooldown.`);await loadSources();}
  catch(error){showError('sources-error',error.message);busy(button,false);}
 }
 function renderSchema() {
  const mappings={africa:['Celsius · m/s · mm · RFC3339','Celsius · km/h · mm · UTC'],eurasia:['Kelvin · knots · humidity fraction · epoch','Celsius · km/h · humidity % · UTC'],americas:['Fahrenheit · mph · rain inches · RFC3339','Celsius · km/h · rain mm · UTC']};
  $('schema-table').innerHTML=(state.meta?.sources||[]).map(s=>{const fields=mappings[s.id]||['Source-specific names and units','Celsius · km/h · UTC'];return `<tr><td><strong>${esc(s.name||s.id)}</strong></td><td>${esc(fields[0])}</td><td>${esc(fields[1])}</td><td>${esc(s.engine||'See source health')}</td></tr>`;}).join('');
  $('engine-mode-note').textContent=state.meta?.mode==='distributed'?'Distributed mode uses SQLite, PostgreSQL, and MySQL in separate services. The source wrapper handles each local schema.':'Easy demo mode runs independent source services with separate SQLite databases and different legacy schemas. Use the included Docker setup to demonstrate SQLite, PostgreSQL, and MySQL together.';
 }
 function bind() {
  window.addEventListener('hashchange',navigate);$('mobile-menu').addEventListener('click',()=>{const open=$('sidebar').classList.toggle('open');$('mobile-menu').setAttribute('aria-expanded',String(open));});
  document.addEventListener('keydown',e=>{if(e.key==='Escape'){$('sidebar').classList.remove('open');$('mobile-menu').setAttribute('aria-expanded','false');$('map-tooltip').hidden=true;}});
  document.addEventListener('click',e=>{if(window.innerWidth<=760&&!$('sidebar').contains(e.target)&&!$('mobile-menu').contains(e.target)){$('sidebar').classList.remove('open');$('mobile-menu').setAttribute('aria-expanded','false');}});
  $('overview-refresh').addEventListener('click',()=>refreshOverview($('overview-refresh')));
  $('spotlight-city').addEventListener('change',()=>{state.spotlight=$('spotlight-city').value;renderMap();renderSpotlight();});
  $('query-continent').addEventListener('change',()=>updateLocationFilters(true));$('query-country').addEventListener('change',()=>updateLocationFilters());
  $('query-form').addEventListener('submit',runQuery);$('benchmark-button').addEventListener('click',runBenchmark);$('query-export').addEventListener('click',exportCSV);
  $('query-form').addEventListener('change',()=>{if(state.queryLoaded)$('query-result-meta').textContent='Filters changed · run query to update results; export uses displayed result filters';});
  $('query-clear-dates').addEventListener('click',()=>{$('query-since').value='';$('query-until').value='';if(state.queryLoaded)$('query-result-meta').textContent='Date filters cleared · run query to update results';});
  $('page-previous').addEventListener('click',()=>{if(state.queryPage>0){state.queryPage--;renderQueryTable();}});$('page-next').addEventListener('click',()=>{if((state.queryPage+1)*state.pageSize<(state.query?.rows?.length||0)){state.queryPage++;renderQueryTable();}});
  $('forecast-form').addEventListener('change',()=>{state.forecastLoaded=false;state.forecastSerial++;busy($('forecast-button'),false);$('forecast-output').hidden=true;showError('forecast-error','');});
  $('forecast-form').addEventListener('submit',loadForecast);$('tab-local').addEventListener('click',()=>setForecastKind('local'));$('tab-live').addEventListener('click',()=>setForecastKind('live'));
  $('world-search-form').addEventListener('submit',searchWorld);$('world-country').addEventListener('change',resetWorldResults);$('world-city-search').addEventListener('input',resetWorldResults);
  $('world-coordinate-form').addEventListener('submit',loadWorldCoordinates);$('world-retry-countries').addEventListener('click',loadWorldCountries);
  for(const id of ['world-retry-weather','world-refresh-weather'])$(id).addEventListener('click',()=>{if(state.worldSelected)loadWorldWeather(state.worldSelected);});
  $('world-save-button').addEventListener('click',saveWorldHistory);$('world-open-saved').addEventListener('click',openWorldSaved);
  document.querySelectorAll('[data-world-example]').forEach(button=>button.addEventListener('click',()=>{$('world-city-search').value=button.dataset.worldExample;$('world-country').value=state.countries.some(c=>c.code===button.dataset.worldCountry)?button.dataset.worldCountry:'';worldCountryHint();searchWorld();}));
  $('live-search-form').addEventListener('submit',searchLive);$('sources-refresh').addEventListener('click',()=>loadSources($('sources-refresh')));
 }
 async function boot() {
  bind();updateClock();setInterval(updateClock,30000);navigate();
  const countriesReady=loadWorldCountries();
  try{state.meta=await api('/api/meta');populateMetadata();navigate();await Promise.allSettled([countriesReady,loadSources()]);}
  catch(error){showError('global-error',error.message);$('data-note').textContent='The weather federation is not connected. Keep the server terminal open and refresh this page.';$('mode-badge').textContent='DISCONNECTED';$('mode-badge').className='badge badge-red';$('network-status').textContent='Server unavailable';$('network-dot').className='status-dot error';}
 }
 boot();
})();
