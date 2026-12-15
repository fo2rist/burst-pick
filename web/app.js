'use strict';
const $ = id => document.getElementById(id);
let state = {groups:[],folder:'',trashCount:0}, mode = 'all', hideComplete = false, continuous = false, index = 0, busy = false, analyzing = false, activePhotoID = null;
let settings = {gap:1,adjacentGap:1,auto:false};
const analyses = new Map();
let viewerPhoto = null, analysisRun = 0, stopping = false;
let analysisProgress={done:0,total:0};
const analyzingPhotos=new Set();
function needsAnalysis(p){return !analyses.has(p.id)||!!analyses.get(p.id).error;}
let loadingFolder=null, confirmationPending=false;
const photoZoom = new Map(),gridZoom = new Map();let viewerZoom=null;
const photoGroups=new Map(),groupWinners=new Map(),gridCards=new Map(),gridMounts=new Map();
let gridObserver=null;
const pendingDetail=new WeakMap();
function releaseImage(img){cancelDetail(img);img.onload=img.onerror=null;img.removeAttribute('src');}
function cancelDetail(img){const full=pendingDetail.get(img);if(full){full.onload=full.onerror=null;full.removeAttribute('src');pendingDetail.delete(img);}}
// Only thumbnails inside (or just beside) their scroll viewport own an image source.
function thumbnailWindow(root){
 const entries=new Map();let paused=false;
 const observer=new IntersectionObserver(changes=>{for(const change of changes){const entry=entries.get(change.target);if(!entry)continue;entry.near=change.isIntersecting;sync(change.target,entry);}},{root,rootMargin:'64px'});
 function sync(img,entry){if(entry.near&&!paused&&img.isConnected){if(!img.hasAttribute('src')){img.style.visibility='';img.src=entry.src;}}else img.removeAttribute('src');}
 return {unobserve(img){observer.unobserve(img);entries.delete(img);releaseImage(img);},observe(img,src){entries.set(img,{src,near:false});observer.observe(img);},pause(value){paused=value;for(const [img,entry]of entries)sync(img,entry);},clear(){observer.disconnect();for(const img of entries.keys())releaseImage(img);entries.clear();}};
}
const sidebarImages=thumbnailWindow(document.querySelector('aside')),filmstripImages=thumbnailWindow($('viewerfilmstrip'));
function clearGrid(){gridObserver?.disconnect();gridObserver=null;for(const cleanup of gridMounts.values())cleanup();gridMounts.clear();gridCards.clear();gridZoom.clear();$('cards').replaceChildren();}
function unloadCard(card){if(!gridMounts.has(card))return;gridMounts.get(card)();gridMounts.delete(card);gridZoom.delete(card.dataset.id);card.replaceChildren();card.classList.remove('mounted');}
function mountCard(card){if(gridMounts.has(card)||!card.isConnected||$('viewer').open)return;const p=photoGroups.get(card.dataset.id)?.photos.find(p=>p.id===card.dataset.id);if(!p)return;fillCard(card,p,Number(card.dataset.position));fitGridCards(card);}
function observeGrid(){gridObserver?.disconnect();if(!continuous)return;if($('viewer').open){for(const card of gridCards.values())if(gridMounts.has(card))unloadCard(card);return;}gridObserver=new IntersectionObserver(changes=>{for(const entry of changes){const card=entry.target;if(gridCards.get(card.dataset.id)!==card)continue;if(entry.isIntersecting)mountCard(card);else unloadCard(card);}},{rootMargin:'350px 0px'});for(const card of gridCards.values())gridObserver.observe(card);}
function refreshWinners(){groupWinners.clear();for(const g of state.groups)groupWinners.set(g.id,winner(g));}
function requestDetail(p,img,label){
 if(img.dataset.full==='1'||img.dataset.detailLoading==='1'||img.dataset.detailError==='1')return;
 img.dataset.detailLoading='1';label.title='Loading full-resolution photo…';const full=new Image();pendingDetail.set(img,full);
 full.onload=()=>{pendingDetail.delete(img);if(img.isConnected&&img.dataset.photoId===p.id){img.dataset.full='1';img.dataset.detailLoading='0';img.src=full.src;label.title='Zoom relative to original photo pixels';}};
 full.onerror=()=>{pendingDetail.delete(img);if(img.isConnected&&img.dataset.photoId===p.id){img.dataset.detailLoading='0';img.dataset.detailError='1';label.title='Full-resolution rendering unavailable; showing the quick preview.';message('Could not load full-resolution detail for '+p.name,true);}};
 full.src='/api/preview/'+p.id+'?full=1';
}
// A scrollable image plane supports trackpad pinch, Safari gestures, touch pinch,
// and dragging. Scale labels report displayed pixels relative to the JPEG preview.
function attachZoom(box,media,img,label,fitButton,{saved={scale:1,left:0,top:0},allow=()=>true,onChange=()=>{},pixelWidth=0,pixelHeight=0,onDetail=()=>{}}={}){
 let scale=saved.scale||1,fitScale=1,nativeWidth=pixelWidth,nativeHeight=pixelHeight,ready=false,lastWidth=0,lastHeight=0,pointers=new Map(),pan=null,pinch=null,gesture=null;
 const suppress=()=>box.dataset.zoomInteracting=String(Date.now()+400);
 function layout(){if(!nativeWidth||!box.clientWidth||!box.clientHeight)return;fitScale=Math.min(box.clientWidth/nativeWidth,box.clientHeight/nativeHeight);const width=nativeWidth*fitScale*scale,height=nativeHeight*fitScale*scale;Object.assign(media.style,{width:width+'px',height:height+'px',left:Math.max(0,(box.clientWidth-width)/2)+'px',top:Math.max(0,(box.clientHeight-height)/2)+'px'});label.textContent=Math.round(fitScale*scale*100)+'%';label.title=img.dataset.detailLoading==='1'?'Loading full-resolution photo…':'Zoom relative to original photo pixels';box.classList.toggle('zoomed',scale>1.001);lastWidth=box.clientWidth;lastHeight=box.clientHeight;}
 function save(){onChange({scale,left:box.scrollLeft,top:box.scrollTop,percent:fitScale*scale*100});}
 function zoomAt(next,x,y){if(!ready||!allow())return;const r=box.getBoundingClientRect(),px=x-r.left,py=y-r.top;const oldW=nativeWidth*fitScale*scale,oldH=nativeHeight*fitScale*scale;const ix=(box.scrollLeft+px-Math.max(0,(box.clientWidth-oldW)/2))/oldW,iy=(box.scrollTop+py-Math.max(0,(box.clientHeight-oldH)/2))/oldH;scale=Math.max(1,Math.min(Math.max(8,4/fitScale),next));layout();const w=nativeWidth*fitScale*scale,h=nativeHeight*fitScale*scale;box.scrollLeft=ix*w+Math.max(0,(box.clientWidth-w)/2)-px;box.scrollTop=iy*h+Math.max(0,(box.clientHeight-h)/2)-py;save();if(w*(window.devicePixelRatio||1)>img.naturalWidth*1.05)onDetail();}
 function reset(){scale=1;box.dataset.zoomInteracting='0';box.scrollLeft=0;box.scrollTop=0;layout();save();}
 function load(){if(!img.naturalWidth)return;const first=!ready,left=box.scrollLeft,top=box.scrollTop;const longest=Math.max(pixelWidth,pixelHeight,img.naturalWidth,img.naturalHeight),ratio=img.naturalWidth/img.naturalHeight;nativeWidth=ratio>=1?longest:longest*ratio;nativeHeight=ratio>=1?longest/ratio:longest;ready=true;layout();box.scrollLeft=first?saved.left||0:left;box.scrollTop=first?saved.top||0:top;if(scale>1&&nativeWidth*fitScale*scale*(window.devicePixelRatio||1)>img.naturalWidth*1.05)onDetail();}
 function wheel(e){if(!(e.ctrlKey||e.metaKey)||!allow())return;e.preventDefault();suppress();zoomAt(scale*Math.exp(-e.deltaY*.01),e.clientX,e.clientY);}
 function down(e){if(!allow()||e.button>0)return;pointers.set(e.pointerId,{x:e.clientX,y:e.clientY});if(e.pointerType==='touch'||scale>1){box.setPointerCapture(e.pointerId);e.preventDefault();}if(pointers.size===2){const [a,b]=[...pointers.values()];pinch={distance:Math.hypot(a.x-b.x,a.y-b.y),scale};pan=null;suppress();}else if(scale>1){pan={x:e.clientX,y:e.clientY,left:box.scrollLeft,top:box.scrollTop};}}
 function move(e){if(!pointers.has(e.pointerId)||!allow())return;pointers.set(e.pointerId,{x:e.clientX,y:e.clientY});if(pointers.size===2&&pinch){const [a,b]=[...pointers.values()];e.preventDefault();suppress();zoomAt(pinch.scale*Math.hypot(a.x-b.x,a.y-b.y)/Math.max(1,pinch.distance),(a.x+b.x)/2,(a.y+b.y)/2);}else if(pan&&scale>1){const dx=e.clientX-pan.x,dy=e.clientY-pan.y;if(Math.abs(dx)+Math.abs(dy)>3){e.preventDefault();suppress();box.scrollLeft=pan.left-dx;box.scrollTop=pan.top-dy;save();}}}
 function up(e){pointers.delete(e.pointerId);if(pinch)suppress();pinch=null;pan=null;}
 function gestureStart(e){if(!allow())return;e.preventDefault();gesture=scale;suppress();}
 function gestureChange(e){if(gesture===null||!allow())return;e.preventDefault();const r=box.getBoundingClientRect();zoomAt(gesture*e.scale,e.clientX||r.left+r.width/2,e.clientY||r.top+r.height/2);suppress();}
 function gestureEnd(e){if(gesture!==null){e.preventDefault();gesture=null;suppress();}}
 const events=[['wheel',wheel,{passive:false}],['pointerdown',down],['pointermove',move],['pointerup',up],['pointercancel',up],['gesturestart',gestureStart,{passive:false}],['gesturechange',gestureChange,{passive:false}],['gestureend',gestureEnd,{passive:false}]];
 for(const [name,fn,opts]of events)box.addEventListener(name,fn,opts);img.addEventListener('load',load);img.draggable=false;fitButton.onclick=reset;
 const observer=new ResizeObserver(()=>{if(ready&&(box.clientWidth!==lastWidth||box.clientHeight!==lastHeight))layout();});observer.observe(box);layout();if(img.complete)load();
 return {reset,layout,state(){return {scale,left:box.scrollLeft,top:box.scrollTop,percent:fitScale*scale*100};},destroy(){observer.disconnect();for(const [name,fn,opts]of events)box.removeEventListener(name,fn,opts);img.removeEventListener('load',load);}};
}
function el(tag, text, className) {const e=document.createElement(tag);if(text!==undefined)e.textContent=text;if(className)e.className=className;return e;}
let toastTimer;function message(text='',error=false){clearTimeout(toastTimer);$('message').textContent=text;$('message').classList.toggle('error',error);if(text)toastTimer=setTimeout(()=>{$('message').textContent='';$('message').classList.remove('error');},5000);}
async function api(path,body){const response=await fetch('/api/'+path,body===undefined?{}:{method:'POST',keepalive:path==='selection',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)});const data=await response.json();if(!response.ok)throw new Error(data.error||response.statusText);return data;}
function groupDecisionState(g){
 if(g.photos.length&&g.photos.every(p=>p.decision==='keep'))return 'complete';
 if(g.photos.length&&g.photos.every(p=>p.decision==='delete'))return 'rejected';
 if(g.photos.length&&g.photos.every(p=>p.decision==='keep'||p.decision==='delete'))return 'reviewed';
 return 'undecided';
}
function visible(){return state.groups.filter(g=>(mode==='all'||g.burst)&&(!hideComplete||groupDecisionState(g)!=='complete'));}
function current(){return visible()[index];}
function reviewPhotos(){return continuous?visible().flatMap(g=>g.photos):current()?.photos||[];}
function photoGroup(p){return photoGroups.get(p.id);}
function renderReviewMode(){for(const id of ['reviewmode','viewerreviewmode']){const button=$(id);button.classList.toggle('active',continuous);button.setAttribute('aria-pressed',String(continuous));button.setAttribute('aria-label',`Continuous review ${continuous?'on':'off'}`);button.title=continuous?'Continuous review — switch to Bursts':'Burst review — switch to Continuous';button.disabled=busy;}}
function toggleContinuous(){if(busy)return;continuous=!continuous;render();if(continuous&&!$('viewer').open)gridCards.get(activePhotoID)?.scrollIntoView({block:'nearest'});if($('viewer').open&&viewerPhoto)updateViewerDecision();}
$('reviewmode').onclick=toggleContinuous;$('viewerreviewmode').onclick=toggleContinuous;
function timeLabel(p){return new Date(p.time).toLocaleTimeString([],{hour:'2-digit',minute:'2-digit',second:'2-digit'});}
function dateLabel(p){return new Date(p.time).toLocaleDateString([],{year:'numeric',month:'short',day:'numeric'});}
function winner(g){const candidates=g.photos.filter(p=>analyses.has(p.id)&&!analyses.get(p.id).error);const framed=candidates.filter(p=>!analyses.get(p.id).edgeTouch);return (framed.length?framed:candidates).sort((a,b)=>analyses.get(b.id).sharpness-analyses.get(a.id).sharpness)[0];}
function setSuggestedStar(filename,suggested){let star=filename.querySelector('.suggested-star');if(!suggested){star?.remove();return;}if(!star){star=el('span','★','suggested-star');star.title='Suggested photo';star.setAttribute('role','img');star.setAttribute('aria-label','Suggested photo');filename.append(star);}}
function fillScore(target,p,best){target.replaceChildren();const result=analyses.get(p.id);if(result?.error){target.append(el('span','Analysis unavailable','score'));const hint=el('p',result.error);hint.title=result.error;target.append(hint);}else if(result){target.append(el('span',`Focus ${Math.round(result.sharpness).toLocaleString()}`,'score'+(best?.id===p.id?' recommended':'')),el('p',`${result.subject}${result.edgeTouch?' · near frame edge':''}`));}else target.append(el('span','Not analyzed','score'),el('p','Choose by framing, moment, and focus.'));}
function updateScores(){const g=current();if(!g)return;refreshWinners();for(const card of gridMounts.keys()){const group=photoGroups.get(card.dataset.id),p=group?.photos.find(p=>p.id===card.dataset.id);if(!p)continue;const best=groupWinners.get(group.id);fillScore(card.querySelector('.focusline'),p,best);setSuggestedStar(card.querySelector('.filename'),best?.id===p.id);}if($('viewer').open&&viewerPhoto)updateViewerScore();$('suggest').disabled=busy||!groupWinners.get(g.id);}
const decisionOptions=[['delete','Delete','X'],['undecided','Undecided','U'],['keep','Keep','C']];
// Shared by grid cards and the full-window viewer: one selector implementation.
function decisionSelector(p,viewer=false){const group=el('div',undefined,'decision'+(viewer?' viewerdecision':''));group.dataset.component='photo-decision';group.setAttribute('role','group');group.setAttribute('aria-label',`Decision for ${p.name}`);for(const [value,label,key]of decisionOptions){const b=el('button',label,'decision-'+value+(p.decision===value?' active':''));if(viewer)b.id='viewer'+value;b.dataset.decision=value;b.disabled=busy;b.setAttribute('aria-pressed',String(p.decision===value));b.setAttribute('aria-label',`${label} ${p.name}`);b.title=`${label} (${key}; Shift+${key} to advance)`;b.onclick=()=>setDecision(p,value);group.append(b);}return group;}
function renderProgress(){const {done,total}=analysisProgress;$('analyzealllabel').textContent=analyzing?'Stop analysis':'Analyze all';$('analyzeall').disabled=busy||stopping||(!analyzing&&!state.groups.some(g=>g.photos.some(needsAnalysis)));$('analysisprogress').max=total||1;$('analysisprogress').value=done;$('analysisprogress').hidden=!analyzing||!total;const g=current();$('analyze').hidden=settings.auto||!g?.photos.some(needsAnalysis);$('analyze').disabled=busy||analyzing;for(const row of $('groups').children){const active=state.groups.find(g=>g.id===row.dataset.groupId)?.photos.some(p=>analyzingPhotos.has(p.id))||false;row.querySelector('.groupanalysis').hidden=!active;row.setAttribute('aria-busy',String(active));}}
function setProgress(done,total){analysisProgress={done,total};renderProgress();}
function setBusy(value){busy=value;for(const id of ['scan','settingsbutton','gap','adjacentgap','auto','autoreject','applysettings','cancelsettings'])$(id).disabled=value;}
// Keep unchanged nodes connected while scan batches grow or regroup the list.
// Detaching an image forces the viewport observer to load it again on a later frame.
function syncChildren(parent,nodes,dispose){
 if(!parent.firstElementChild){parent.replaceChildren(...nodes);return;}
 const retained=new Set(nodes);
 for(const child of [...parent.children])if(!retained.has(child)){dispose(child);child.remove();}
 let cursor=parent.firstElementChild;
 for(const node of nodes){
  if(node===cursor)cursor=cursor.nextElementSibling;
  else parent.insertBefore(node,cursor);
 }
}
// Serialize saves and collapse rapid key repeats to the latest selection.
let selectionSave=Promise.resolve(),pendingSelection=null,lastSelection=null,showingFallback=false;
function rememberSelection(explicit=false){
 if(!activePhotoID||loadingFolder||state.scanning)return;
 if(lastSelection===activePhotoID&&(!explicit||!showingFallback))return;
 showingFallback=false;
 lastSelection=activePhotoID;
 const request={folder:state.folder,id:activePhotoID};
 pendingSelection=request;
 selectionSave=selectionSave.then(async()=>{
  if(pendingSelection!==request)return;
  try{await api('selection',request);}
  catch(e){
   if(state.folder===request.folder&&lastSelection===request.id){
    lastSelection=null;
    message('Could not save selection: '+e.message,true);
   }
  }
 });
}
function restoreSelection(){
 index=0;activePhotoID=null;
 const groups=visible();
 if(state.selectedPhoto){
  for(const [i,g] of groups.entries()){
   const photo=g.photos.find(p=>p.name===state.selectedPhoto||p.files.includes(state.selectedPhoto));
   if(photo){index=i;activePhotoID=photo.id;break;}
  }
 }
 // Opening a folder or showing a filtered fallback isn't a review action.
 showingFallback=!activePhotoID;
 lastSelection=activePhotoID||groups[0]?.photos[0].id;
}
function highlightGroup(force=false){
 const parent=$('groups'),row=parent.children[index];
 const previous=parent.querySelector('.current');
 if(previous===row&&parent.dataset.currentIndex===String(index)&&!force)return;
 parent.dataset.currentIndex=index;
 previous?.classList.remove('current');
 row?.classList.add('current');
 if(!row)return;
 // Scroll only the sidebar. scrollIntoView would also move the photo grid.
 const sidebar=document.querySelector('aside');
 const bounds=sidebar.getBoundingClientRect(),rect=row.getBoundingClientRect();
 if(rect.top<bounds.top)sidebar.scrollTop+=rect.top-bounds.top;
 else if(rect.bottom>bounds.bottom)sidebar.scrollTop+=rect.bottom-bounds.bottom;
}
function renderGroups(gs){
 $('groupcount').textContent=gs.length;
 const parent=$('groups');
 const previous=new Map();
 for(const button of parent.children)previous.set(button.dataset.cover,button);
 const buttons=gs.map((group,i)=>{
  const cover=group.photos[0];
  let b=previous.get(cover.id);
  if(!b){
   b=el('button');b.dataset.cover=cover.id;
   const thumb=el('img',undefined,'groupthumb');
   sidebarImages.observe(thumb,'/api/preview/'+cover.id+'?thumb=1');
   thumb.alt='';thumb.loading='lazy';thumb.decoding='async';thumb.width=56;thumb.height=56;thumb.onerror=()=>{thumb.style.visibility='hidden';};
   const t=el('span',undefined,'grouptext');t.append(el('strong'),el('small'));
   const line=el('span',undefined,'groupanalysis');line.setAttribute('aria-hidden','true');
   b.append(thumb,t,el('span',undefined,'groupbadge'),line);
  }
  b.querySelector('strong').textContent=timeLabel(cover);
  b.querySelector('small').textContent=dateLabel(cover);
  b.disabled=busy;b.dataset.groupId=group.id;
  const line=b.querySelector('.groupanalysis');line.hidden=!group.photos.some(p=>analyzingPhotos.has(p.id));b.setAttribute('aria-busy',String(!line.hidden));
  const badge=b.querySelector('.groupbadge');badge.textContent=group.photos.length;badge.className='groupbadge '+groupDecisionState(group);
  b.setAttribute('aria-label',`Group ${i+1}, ${group.photos.length} photos`);b.onclick=()=>navigate(i);
  return b;
 });
 syncChildren(parent,buttons,b=>sidebarImages.unobserve(b.querySelector('img')));
}
function renderCards(photos){
 const cards=photos.map((p,i)=>{
  const card=el('article',undefined,'card');card.dataset.id=p.id;card.dataset.ratio=p.width&&p.height?p.width/p.height:4/3;
  card.setAttribute('aria-label',p.name);gridCards.set(p.id,card);
  if(!continuous)fillCard(card,p,i);
  card.dataset.position=i;card.classList.toggle('kept',p.decision==='keep');
  card.classList.toggle('currentphoto',p.id===activePhotoID);card.setAttribute('aria-current',String(p.id===activePhotoID));
  return card;
 });
 $('cards').replaceChildren(...cards);
}
function render(){
 clearGrid();
 refreshWinners();filmstripState=null;
 const gs=visible();index=Math.max(0,Math.min(index,gs.length-1));const g=loadingFolder?null:gs[index];
 if(g&&!g.photos.some(p=>p.id===activePhotoID))activePhotoID=g.photos[0].id;
 if(state.folder)sessionStorage.setItem('burstpick-view',JSON.stringify({hideComplete,continuous}));
 renderReviewMode();
 $('all').classList.toggle('active',mode==='all');$('bursts').classList.toggle('active',mode==='bursts');$('all').setAttribute('aria-pressed',mode==='all');$('bursts').setAttribute('aria-pressed',mode==='bursts');
 $('hidecomplete').disabled=busy;$('hidecomplete').classList.toggle('active',hideComplete);$('hidecomplete').setAttribute('aria-pressed',String(hideComplete));$('hidecomplete').title=$('hidecomplete').ariaLabel=hideComplete?'Show completed groups':'Hide completed groups (only Keep photos left)';
 $('summary').textContent=loadingFolder?'Loading':state.folder?`${state.fileCount} files · ${state.groups.reduce((n,g)=>n+g.photos.length,0)} photos · ${state.groups.filter(g=>g.burst).length} bursts`:'ORF · Ricoh DNG / PEF · JPEG + more';
 const shownFolder=loadingFolder||state.folder;$('folderlocation').textContent=shownFolder?shownFolder.split('/').filter(Boolean).pop()||shownFolder:'No folder open';$('folderlocation').title=shownFolder;document.querySelector('.folderinfo').classList.toggle('loading',!!loadingFolder);
 $('undo').disabled=busy||!state.trashCount;
 renderProgress();const marked=state.groups.flatMap(g=>g.photos).filter(p=>p.decision==='delete').length;$('selectedcount').textContent=marked;$('deleteselected').setAttribute('aria-label',`Move ${marked} selected photos to macOS Trash`);$('deleteselected').disabled=busy||!marked;
 $('warnings').replaceChildren(...(state.warnings||[]).map(t=>el('div',t)));
 renderGroups(gs);
 if(loadingFolder){
  activePhotoID=null;
  $('welcome').hidden=$('review').hidden=true;
  return;
 }
 renderCards(g?reviewPhotos():[]);
 $('welcome').hidden=!!g;$('review').hidden=!g;
 if(!g){if($('viewer').open){$('viewer').close();viewerZoom?.destroy();viewerPhoto=null;}activePhotoID=null;$('welcome').querySelector('h2').textContent=state.folder?(hideComplete?'No incomplete groups to review':mode==='bursts'?'No bursts to review':'No photos in this folder'):'A whole shoot. A few great frames.';return;}
 updateGroupControls();
 rememberSelection();
 fitGridCards();observeGrid();
 if($('viewer').open){if(!g.photos.some(p=>p.id===viewerPhoto?.id)&&!busy)openViewer(g.photos.find(p=>p.id===activePhotoID)||g.photos[0],true);else updateViewerDecision();}fitGridCards();
}
let showInfo=false;
function captureFields({iso,aperture,seconds,bias,focalLength,program,metering,flash}={}){
 const decimal=n=>Number(n.toFixed(1));
 const shutter=seconds>=0.3?Number(seconds.toFixed(2))+' s':'1/'+Math.round(1/seconds)+' s';
 return [
  ['Sensitivity',iso>0?'ISO '+(iso>=10000?Math.floor(iso/1000)+'k':iso):null],
  ['Aperture',aperture>0?'ƒ/'+decimal(aperture):null],
  ['Shutter speed',seconds>0?shutter:null],
  ['Exposure compensation',bias!=null?(bias>=0?'+':'')+bias.toFixed(1)+' EV':null],
  ['Focal length',focalLength>0?decimal(focalLength)+' mm':null],
  ['Exposure program',[null,'M','P','A','S','Creative','Action','Portrait','Scenic','B'][program]],
  ['Metering',[null,'Average','Center-weighted average','Spot','Multi-spot','ESP','Partial'][metering]],
  ['Flash',flash==null?null:flash&32?'No flash':((flash&24)===24?'Auto flash':'Flash')+(flash&1?' on':' off')]
 ];
}

function meteringIcon(mode){
 const dot='<circle cx="12" cy="10" r="2" fill="currentColor" stroke="none"/>';
 const marks=[
  null,
  '<path d="M6 7h12M6 10h12M6 13h12"/>',
  '<circle cx="12" cy="10" r="5"/>'+dot,
  dot,
  '<path d="M7 8h.1M17 12h.1" stroke-width="3" stroke-linecap="round"/>'+dot,
  '<path d="M12 2v4m0 8v4M2 10h6m8 0h6"/><circle cx="12" cy="10" r="4"/>'+dot,
  '<circle cx="12" cy="10" r="4"/>'
 ];
 return `<svg class="metering-icon" viewBox="0 0 24 20" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><rect x="2" y="2" width="20" height="16" rx="2.5"/>${marks[mode]}</svg>`;
}

function flashIcon(flash){
 const auto=(flash&24)===24;
 const bolt=flash&1?'M11 2H17L13 10H19L8 22L11 14H5Z':'M9 8L5 14H11L8 22L13 16M11 5L12 2H18L14 10H18L16 12M3 3L21 21';
 const mark=auto?'<path d="M17 8L19.5 2L22 8M18 6H21"/>':'';
 return `<svg class="flash-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${bolt}" transform="${auto?'translate(-2 1) scale(.9)':''}"/>${mark}</svg>`;
}

// Sample the whole preview, independently of zoom and pan.
function drawHistogram(img,canvas){
 if(!img.complete||!img.naturalWidth)return;
 const sample=el('canvas');
 sample.width=192;sample.height=128;
 const ctx=sample.getContext('2d');
 ctx.drawImage(img,0,0,sample.width,sample.height);
 const pixels=ctx.getImageData(0,0,sample.width,sample.height).data;
 const bins=new Uint32Array(128);
 for(let i=0;i<pixels.length;i+=4){
  const luma=(54*pixels[i]+183*pixels[i+1]+19*pixels[i+2])>>8;
  bins[luma>>1]++;
 }
 const plot=canvas.getContext('2d'),peak=Math.max(...bins);
 plot.clearRect(0,0,canvas.width,canvas.height);
 plot.fillStyle='#ffffffd9';
 bins.forEach((count,x)=>plot.fillRect(x,canvas.height,1,-canvas.height*Math.sqrt(count/peak)));
}
function photoInfo(img,p){
 const info=el('div',undefined,'photo-info'),panel=el('div',undefined,'info-panel');
 const toggle=el('button',undefined,'info-toggle');
 toggle.type='button';
 toggle.innerHTML='<svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" aria-hidden="true"><circle cx="10" cy="10" r="8.5"/><path class="info-mark" d="M10 6v.4M9 9h1v5m-1.3 0h2.6"/><path class="close-mark" d="M7 7l6 6m0-6-6 6"/></svg>';
 toggle.onclick=toggleInfo;
 info.append(panel,toggle);
 const histogram=el('canvas');
 histogram.width=128;histogram.height=40;
 histogram.setAttribute('role','img');histogram.setAttribute('aria-label','Preview brightness histogram');
 function refresh(){
  toggle.title=(showInfo?'Hide':'Show')+' image info (I)';
  toggle.setAttribute('aria-label',toggle.title);
  toggle.setAttribute('aria-expanded',String(showInfo));
  panel.hidden=!showInfo;
  if(!showInfo)return;
  panel.replaceChildren(...captureFields(p.capture).map(([label,value])=>{
   const cell=el('span',value||'—');
   if(value&&label==='Sensitivity')cell.title='ISO '+p.capture.iso;
   if(value&&(label==='Metering'||label==='Flash')){
    const metering=label==='Metering';
    cell.setAttribute('role','img');
    cell.innerHTML=metering?meteringIcon(p.capture.metering):flashIcon(p.capture.flash);
    cell.title=metering?value+' metering':value;
   }
   cell.setAttribute('aria-label',cell.title||label+': '+(value||'Unavailable'));
   return cell;
  }),histogram);
  drawHistogram(img,histogram);
 }
 info.refresh=refresh;
 refresh();
 return info;
}
function toggleInfo(){
 showInfo=!showInfo;
 for(const info of document.querySelectorAll('.photo-info'))info.refresh();
}
function drawFocusArea(media,region){
 media.querySelector('.region')?.remove();
 if(!region)return;
 const [x,y,w,h]=region,box=el('div',undefined,'region');
 Object.assign(box.style,{left:x*100+'%',top:y*100+'%',width:w*100+'%',height:h*100+'%'});
 media.append(box);
}
let showFocusArea=false;
function updateViewerFocus(){
 drawFocusArea($('viewermedia'),showFocusArea?analyses.get(viewerPhoto.id)?.region:null);
}
function fillCard(card,p,i){
  const best=groupWinners.get(photoGroup(p)?.id);
  card.classList.add('mounted');card.classList.toggle('currentphoto',p.id===activePhotoID);card.setAttribute('aria-current',String(p.id===activePhotoID));card.onpointerdown=()=>selectPhoto(p);
  const top=el('div',undefined,'cardtop');const filename=el('span',undefined,'filename');filename.append(el('span',i<9?String(i+1):'','number'),el('span',p.name,'filename-text'));filename.title=p.files.join(' + ');setSuggestedStar(filename,best?.id===p.id);const tools=el('div',undefined,'zoomtools'),zoomLabel=el('output','Fit','zoomscale'),fit=el('button','Fit','fit');zoomLabel.setAttribute('aria-label',`Zoom scale for ${p.name}`);fit.setAttribute('aria-label',`Fit ${p.name}`);fit.title='Fit photo (0)';tools.append(zoomLabel,fit);const details=el('div',undefined,'carddetails');details.append(el('span',p.files.length>1?`${p.files.length} files`:p.name.split('.').pop().toUpperCase(),'tag'),tools);top.append(filename,decisionSelector(p),details);card.append(top);
  const box=el('div',undefined,'imagebox gridviewport');const media=el('div',undefined,'photomedia');const img=el('img');img.dataset.photoId=p.id;img.dataset.full='0';img.src='/api/preview/'+p.id;img.alt=p.name;img.loading=i<4?'eager':'lazy';img.draggable=false;img.onerror=()=>{box.replaceChildren(el('div','Preview unavailable. This RAW may require newer macOS camera support.','errorpreview'));};img.onload=()=>{card.dataset.ratio=img.naturalWidth/img.naturalHeight;fitGridCards(card);};media.append(img);box.append(media);
  drawFocusArea(media,analyses.get(p.id)?.region);
  box.onclick=()=>{if(Date.now()<Number(box.dataset.zoomInteracting||0))return;openViewer(p);};const frame=el('div',undefined,'photo-frame');
  const info=photoInfo(img,p);
  img.addEventListener('load',()=>{if(showInfo)info.refresh();});
  frame.append(box,info);card.append(frame);
  const zoom=attachZoom(box,media,img,zoomLabel,fit,{saved:photoZoom.get(p.id),onChange:s=>photoZoom.set(p.id,s),pixelWidth:p.width,pixelHeight:p.height,onDetail:()=>requestDetail(p,img,zoomLabel)});gridZoom.set(p.id,zoom);gridMounts.set(card,()=>{zoom.destroy();releaseImage(img);card.onpointerdown=null;});
  const bottom=el('div',undefined,'cardbottom'),score=el('div',undefined,'focusline');
  fillScore(score,p,best);
  bottom.append(score);card.append(bottom);const overlay=el('div',undefined,'photo-selection-overlay');overlay.setAttribute('aria-hidden','true');card.append(overlay);

}
function updateGroupControls(){const gs=visible(),g=current();if(!g)return;
 $('position').textContent=`${g.burst?'BURST':'PHOTO'} ${index+1} / ${gs.length}`;
 $('timestamp').textContent=`${dateLabel(g.photos[0])}, ${timeLabel(g.photos[0])}`;$('camera').textContent=g.photos[0].model.trim()||'Camera unknown';$('frames').textContent=`${g.photos.length} ${g.photos.length===1?'frame':'frames'}${g.photos.some(p=>p.files.length>1)?' · RAW + JPEG':''}${g.photos[0].timeSource!=='capture time'?' · file modification time':''}`;
 $('prev').disabled=busy||index===0;$('next').disabled=busy||index===gs.length-1;$('analyze').hidden=settings.auto||!g.photos.some(needsAnalysis);$('analyze').disabled=busy||analyzing;$('keepall').disabled=busy||g.photos.every(p=>p.decision==='keep');$('markall').disabled=busy||g.photos.every(p=>p.decision==='delete');$('suggest').disabled=busy||!winner(g);
 const kept=g.photos.filter(p=>p.decision==='keep').length,deleted=g.photos.filter(p=>p.decision==='delete').length,undecided=g.photos.length-kept-deleted;$('selection').textContent=`${kept} kept · ${undecided} undecided · ${deleted} marked Delete`;
 $('burstdeletecount').textContent=`${deleted}/${g.photos.length}`;$('delete').setAttribute('aria-label',`Move ${deleted} of ${g.photos.length} photos in this group to macOS Trash`);$('delete').disabled=busy||!deleted;
 highlightGroup();
}
function fitGridCards(only){const cards=$('cards');if(!cards?.firstElementChild||$('review').hidden)return;const available=Math.max(110,window.innerHeight-(cards.getBoundingClientRect().top+window.scrollY)-38),width=cards.firstElementChild.clientWidth;for(const card of only?[only]:gridCards.values()){const box=gridMounts.has(card)?card.querySelector('.gridviewport'):null,controls=box?card.querySelector('.cardtop').offsetHeight+card.querySelector('.cardbottom').offsetHeight+2:67,ratio=Number(card.dataset.ratio)||4/3,height=Math.max(48,Math.min(width/ratio,available-controls));card.style.height=(height+controls)+'px';if(box){box.style.aspectRatio='auto';box.style.height=height+'px';}}}
window.addEventListener('resize',()=>requestAnimationFrame(()=>fitGridCards()));
function selectPhoto(p){const previous=gridCards.get(activePhotoID);activePhotoID=p.id;rememberSelection(true);const target=visible().indexOf(photoGroup(p));if(target>=0&&target!==index){index=target;updateGroupControls();}if(previous){previous.classList.remove('currentphoto');previous.setAttribute('aria-current','false');}const card=gridCards.get(p.id);if(card){card.classList.add('currentphoto');card.setAttribute('aria-current','true');}}
async function applyDecisions(photos,decision){if(busy||!photos.length)return false;if(photos.every(p=>p.decision===decision))return true;setBusy(true);render();try{const id=current()?.id,result=await api('decision',{ids:photos.map(p=>p.id),decision});state=result.state;restoreAnalysis();const target=visible().findIndex(g=>g.id===id);if(target>=0)index=target;message();return true;}catch(e){message(e.message,true);return false;}finally{setBusy(false);render();}}
async function setDecision(p,decision){if(busy)return false;selectPhoto(p);return applyDecisions([p],decision);}
async function navigate(i){if(busy)return;index=i;$('analysisstatus').textContent='';render();rememberSelection(true);if(continuous)gridCards.get(activePhotoID)?.scrollIntoView({block:'nearest'});else window.scrollTo({top:0,behavior:'instant'});if(settings.auto&&!analyzing)await analyze();}
function advancePreview(p){const gs=visible(),g=current();if(!g)return;const n=g.photos.findIndex(photo=>photo.id===p.id);if(n<0)return;let next=g.photos[n+1];if(!next&&index<gs.length-1){index++;next=gs[index].photos[0];}if(!next)return;activePhotoID=next.id;render();if($('viewer').open){if(viewerPhoto?.id!==next.id)openViewer(next,true);}else document.querySelector(`.card[data-id="${next.id}"]`)?.scrollIntoView({block:'nearest'});}
async function markGroupAndAdvance(decision){const g=current(),nextID=visible()[index+1]?.id;if(g&&await applyDecisions(g.photos,decision)){const target=visible().findIndex(group=>group.id===nextID);if(target>=0&&current()?.id!==nextID)navigateGroup(target-index);}}
async function markCurrent(decision,advance){const p=$('viewer').open?viewerPhoto:current()?.photos.find(p=>p.id===activePhotoID);if(p&&await setDecision(p,decision)&&advance)advancePreview(p);}
function restoreAnalysis(){analyses.clear();photoGroups.clear();for(const g of state.groups)for(const p of g.photos){photoGroups.set(p.id,g);if(p.analysis)analyses.set(p.id,p.analysis);}}
function reconcilePhotos(next){
 // A rescan can replace file contents without changing the path-based photo ID.
 if(next.revision!==state.revision)retainViewerPreviews(new Set());
 // Group IDs and positions can both change when photos disappear.
 const order=visible().flatMap(g=>g.photos.map(p=>p.id)),at=order.indexOf(activePhotoID);
 state=next;restoreAnalysis();
 const groups=visible(),positions=new Map();
 groups.forEach((g,i)=>{for(const p of g.photos)positions.set(p.id,i);});
 if(at>=0){
  for(let distance=0;distance<order.length;distance++){
   const after=order[at+distance],before=order[at-distance];
   const id=positions.has(after)?after:before;
   if(positions.has(id)){index=positions.get(id);activePhotoID=id;return;}
  }
 }
 activePhotoID=null; // render selects the first photo if only new groups remain.
}
function renderAfterChange(reveal=true){
 render();
 if(reveal)revealPhoto();
}
function revealPhoto(){
 if(!$('viewer').open)gridCards.get(activePhotoID)?.scrollIntoView({block:'nearest'});
}
async function refresh(){reconcilePhotos(await api('state'));}
async function analyze(){
 const g=current();if(g)await analyzeGroups([g],false);
}
async function analyzeGroups(groups,all){
 if(busy||analyzing)return;const jobs=groups.flatMap(g=>g.photos.map(p=>({p})));if(!jobs.length)return;
 const queue=jobs.filter(({p})=>needsAnalysis(p));if(!queue.length)return;let done=jobs.length-queue.length;
 analyzing=true;stopping=false;message();const run=++analysisRun,folder=state.folder;const report=()=>{if(state.folder===folder)setProgress(done,jobs.length);};render();report();
 async function worker(){while(queue.length&&run===analysisRun){const {p}=queue.shift();const source=state.groups.flatMap(g=>g.photos).find(photo=>photo.id===p.id);if(!source){done++;report();continue;}const region=[];analyzingPhotos.add(p.id);report();try{const result=await api('analyze/'+p.id,{region});const live=state.groups.flatMap(g=>g.photos).find(photo=>photo.id===p.id);if(live){live.analysis=result;live.analysisRegion=region;analyses.set(p.id,result);}}catch(e){if(state.groups.some(g=>g.photos.some(photo=>photo.id===p.id)))analyses.set(p.id,{error:e.message});}finally{analyzingPhotos.delete(p.id);}done++;updateScores();report();}}
 try{await Promise.all([worker(),worker()]);report();}finally{analyzingPhotos.clear();analyzing=false;stopping=false;setProgress(0,0);render();}
}
function photoFiles(p){return [...p.files,...(p.sidecars||[])];}
let confirmationTransition=null;
function setConfirmationView(grid){
 const d=$('confirm'),changed=d.classList.contains('grid-review')!==grid;
 const before=d.open&&changed?d.getBoundingClientRect():null;
 confirmationTransition?.cancel();confirmationTransition=null;
 for(const content of [$('confirmfiles'),$('confirmpreviews')])for(const animation of content.getAnimations())animation.cancel();
 d.classList.toggle('grid-review',grid);$('confirmfiles').hidden=grid;$('confirmpreviews').hidden=!grid;
 for(const [id,active]of [['confirmlist',!grid],['confirmgrid',grid]]){$(id).classList.toggle('active',active);$(id).setAttribute('aria-pressed',String(active));}
 if(!before||matchMedia('(prefers-reduced-motion: reduce)').matches)return;
 const after=d.getBoundingClientRect(),frame=r=>({left:r.left+'px',top:r.top+'px',width:r.width+'px',height:r.height+'px',margin:0,maxWidth:'none',maxHeight:'none'});
 confirmationTransition=d.animate([frame(before),frame(after)],{duration:240,easing:'cubic-bezier(.2,.8,.2,1)'});
 const animation=confirmationTransition;
 animation.onfinish=()=>{if(confirmationTransition===animation)confirmationTransition=null;};
 $(grid?'confirmpreviews':'confirmfiles').animate([{opacity:0,transform:'translateY(5px)'},{opacity:1,transform:'translateY(0)'}],{duration:200,easing:'ease-out'});
}
$('confirmlist').onclick=()=>setConfirmationView(false);$('confirmgrid').onclick=()=>setConfirmationView(true);
function confirmAction(photos){
 if(confirmationPending)return Promise.resolve(false);confirmationPending=true;
 return new Promise(resolve=>{
  const d=$('confirm');let pending=[...photos],updating=false;
  function updateSummary(){const count=pending.length,names=pending.flatMap(photoFiles);$('confirmtitle').textContent=count?`Move ${count} ${count===1?'photo':'photos'} to trash?`:'No photos marked for deletion';$('confirmtext').textContent=`${names.length} files will move to macOS Trash. Matching sidecars and Affinity edits are included. Undecided and kept photos stay in place. Undo last deletion restores the moved files.`;$('confirmok').disabled=updating||!count;}
  function preview(p,thumb=false){const img=el('img');img.alt=p.name;img.loading='lazy';img.decoding='async';img.src='/api/preview/'+p.id+(thumb?'?thumb=1':'');img.onerror=()=>{img.style.visibility='hidden';};return img;}
  function undoButton(p){const b=el('button',undefined,'confirmundo iconbutton');b.type='button';b.title=`Move ${p.name} back to Undecided`;b.setAttribute('aria-label',b.title);b.append($('undo').querySelector('svg').cloneNode(true));b.onclick=async()=>{
   if(updating)return;updating=true;$('confirmerror').hidden=true;for(const button of d.querySelectorAll('button'))button.disabled=true;
   try{if(await applyDecisions([p],'undecided')){pending=pending.filter(photo=>photo.id!==p.id);for(const container of [$('confirmfiles'),$('confirmpreviews')])for(const item of [...container.children])if(item.dataset.id===p.id)item.remove();}else{$('confirmerror').textContent=$('message').textContent;$('confirmerror').hidden=false;}}
   finally{updating=false;for(const button of d.querySelectorAll('button'))button.disabled=false;updateSummary();}
  };return b;}
  $('confirmfiles').replaceChildren(...photos.map(p=>{const row=el('li',undefined,'confirmrow');row.dataset.id=p.id;const names=el('span',undefined,'confirmnames');for(const name of photoFiles(p))names.append(el('span',name,'confirmfilename'));row.append(preview(p,true),names,undoButton(p));return row;}));
  $('confirmpreviews').replaceChildren(...photos.map(p=>{const card=el('figure',undefined,'confirmphoto');card.dataset.id=p.id;const caption=el('figcaption',p.files.join(' + '));caption.title=photoFiles(p).join(' + ');card.append(preview(p),caption,undoButton(p));return card;}));
  setConfirmationView(false);$('confirmok').textContent='Move to trash';$('confirmerror').hidden=true;updateSummary();d.returnValue='';
  const preventCancel=e=>{if(updating)e.preventDefault();};d.addEventListener('cancel',preventCancel);
  d.addEventListener('close',()=>{d.removeEventListener('cancel',preventCancel);confirmationPending=false;setConfirmationView(false);$('confirmfiles').replaceChildren();$('confirmpreviews').replaceChildren();resolve(d.returnValue==='ok');},{once:true});d.showModal();
 });
}
function acceptFolder(next){analysisRun++;state=next;restoreAnalysis();restoreSelection();photoZoom.clear();$('analysisstatus').textContent='';setProgress(0,0);message(state.fileCount?'':'No supported photos found at the top level of this folder.');}
// Partial groups may move or merge. Only the sidebar can use them before selection is resolved.
function showScanProgress(partial){
 if(!partial.scanning||(partial.scanRead===state.scanRead&&partial.fileCount===state.fileCount))return;
 state=partial;
 renderGroups(visible());
}
async function loadFolder(folder,ongoing=null){
 if(busy)return;
 const previous=state,previousIndex=index,previousActive=activePhotoID;
 loadingFolder=folder;
 state={...state,folder,groups:[],fileCount:0,scanRead:0,scanning:true};
 index=0;restoreAnalysis();setBusy(true);message();render();
 let finished=false,polling=false,timer;
 const poll=async()=>{
  if(polling)return;
  polling=true;
  try{const partial=await api('state');if(!finished)showScanProgress(partial);}
  catch{}finally{polling=false;}
 };
 try{
  if(ongoing){
   // A reload can reconnect to a scan already running in the app.
   while(ongoing.scanning){
    showScanProgress(ongoing);
    await new Promise(resolve=>setTimeout(resolve,90));
    ongoing=await api('state');
   }
   acceptFolder(ongoing);
  }else{
   await selectionSave;
   timer=setInterval(poll,90);
   acceptFolder(await api('scan',{folder,gap:settings.gap}));
  }
 }catch(e){
  state=previous;index=previousIndex;activePhotoID=previousActive;restoreAnalysis();message(e.message,true);
 }finally{
  finished=true;clearInterval(timer);loadingFolder=null;setBusy(false);
  render();highlightGroup(true);revealPhoto();
 }
}
$('scan').onclick=async()=>{
 if(busy)return;
 const previous={text:$('message').textContent,error:$('message').classList.contains('error')};
 setBusy(true);render();
 try{
  const result=await api('choose-folder',{});
  if(!result.cancelled){setBusy(false);return loadFolder(result.folder);}
  message(previous.text,previous.error);
 }catch(e){message(e.message,true);}
 setBusy(false);render();
};
$('settingsbutton').onclick=()=>{if(busy)return;$('gap').value=settings.gap;$('adjacentgap').value=settings.adjacentGap;$('auto').checked=settings.auto;$('autoreject').checked=settings.autoReject;$('settingserror').hidden=true;$('settings').showModal();};
$('cancelsettings').onclick=()=>$('settings').close();
$('settings').addEventListener('cancel',e=>{if(busy)e.preventDefault();});
$('settingsform').onsubmit=async e=>{e.preventDefault();if(busy||!$('settingsform').reportValidity())return;const next={gap:Number($('gap').value),adjacentGap:Number($('adjacentgap').value),auto:$('auto').checked,autoReject:$('autoreject').checked,mode};if(!Number.isFinite(next.gap)||next.gap<.05||next.gap>30||!Number.isFinite(next.adjacentGap)||next.adjacentGap<.05||next.adjacentGap>30)return;setBusy(true);render();$('settingserror').hidden=true;try{const photoID=activePhotoID,result=await api('settings',next);settings=result.settings;state=result.state;restoreAnalysis();index=Math.max(0,visible().findIndex(g=>g.photos.some(p=>p.id===photoID)));$('analysisstatus').textContent='';$('settings').close();}catch(err){$('settingserror').textContent=err.message;$('settingserror').hidden=false;}finally{setBusy(false);render();}};
async function setMode(next){if(busy||mode===next)return;setBusy(true);render();try{const id=current()?.id,result=await api('settings',{...settings,mode:next});settings=result.settings;state=result.state;mode=next;restoreAnalysis();index=Math.max(0,visible().findIndex(g=>g.id===id));}catch(err){message(err.message,true);}finally{setBusy(false);render();}}
$('hidecomplete').onclick=()=>{if(busy)return;const id=current()?.id;hideComplete=!hideComplete;const target=visible().findIndex(g=>g.id===id);if(target>=0)index=target;render();};
$('all').onclick=()=>setMode('all');$('bursts').onclick=()=>setMode('bursts');
$('prev').onclick=()=>navigateGroup(-1);$('next').onclick=()=>navigateGroup(1);$('analyze').onclick=analyze;
$('analyzeall').onclick=()=>{if(analyzing){analysisRun++;stopping=true;renderProgress();}else analyzeGroups(state.groups,true);};
$('suggest').onclick=async()=>{const p=current()&&winner(current());if(p)await setDecision(p,'keep');};$('keepall').onclick=()=>current()&&applyDecisions(current().photos,'keep');$('markall').onclick=()=>current()&&applyDecisions(current().photos,'delete');
async function deleteMarked(photos,confirm=false){if(busy||confirmationPending)return;let rejected=photos.filter(p=>p.decision==='delete');if(!rejected.length)return;if(confirm){if(!await confirmAction(rejected))return;const ids=new Set(rejected.map(p=>p.id));rejected=state.groups.flatMap(g=>g.photos).filter(p=>ids.has(p.id)&&p.decision==='delete');if(!rejected.length)return;}setBusy(true);render();try{const r=await api('trash',{ids:rejected.map(p=>p.id)});await refresh();message(`Moved ${r.moved} files to macOS Trash.`);}catch(e){message(e.message,true);}finally{setBusy(false);renderAfterChange();}}
async function trashFocused(){
 if(busy||confirmationPending)return;
 const p=$('viewer').open?viewerPhoto:current()?.photos.find(p=>p.id===activePhotoID);if(!p)return;
 setBusy(true);render();
 try{
  await api('decision',{id:p.id,decision:'delete'});
  const result=await api('trash',{ids:[p.id]});
  await refresh();message(`Moved ${result.moved} files to macOS Trash.`);
 }catch(e){await refresh().catch(()=>{});message(e.message,true);}
 finally{setBusy(false);renderAfterChange();}
}
$('delete').onclick=()=>current()&&deleteMarked(current().photos);
$('deleteselected').onclick=()=>deleteMarked(state.groups.flatMap(g=>g.photos),true);
$('undo').onclick=async()=>{if(busy)return;setBusy(true);render();try{await api('restore',{});await refresh();message('Restored the last deleted batch.');}catch(e){message(e.message,true);}finally{setBusy(false);renderAfterChange();}};
function revealViewerThumbnail(){const strip=$('viewerfilmstrip'),button=strip.querySelector('.viewerthumb.current');if(!button||!strip.clientWidth)return;const left=button.offsetLeft,right=left+button.offsetWidth;if(left<strip.scrollLeft+3)strip.scrollLeft=Math.max(0,left-3);else if(right>strip.scrollLeft+strip.clientWidth-3)strip.scrollLeft=right-strip.clientWidth+3;}
let filmstripState=null,filmstripBusy=null,filmstripButtons=new Map(),filmstripActive=null;
function renderViewerFilmstrip(){const g=current();if(!g||!viewerPhoto)return;const photos=reviewPhotos(),groups=continuous?visible():[g],track=$('viewerfilmstriptrack'),key=String(continuous)+groups.map(g=>g.photos.map(p=>p.id).join(',')).join('|');if(track.dataset.photos!==key){track.dataset.photos=key;filmstripImages.clear();track.replaceChildren(...groups.flatMap((group,i)=>[...(i?[el('span',undefined,'filmstripseparator')]:[]),...group.photos.map(p=>{const button=el('button',undefined,'viewerthumb');button.type='button';button.dataset.id=p.id;const img=el('img');filmstripImages.observe(img,'/api/preview/'+p.id+'?thumb=1');img.alt='';img.width=32;img.height=32;img.decoding='async';img.draggable=false;img.onerror=()=>img.style.visibility='hidden';button.append(img,el('span',undefined,'thumb-decision-dot'));button.onclick=()=>{const photo=reviewPhotos().find(photo=>photo.id===p.id);if(photo&&!busy)openViewer(photo,true);};return button;})]));$('viewerfilmstrip').scrollLeft=0;filmstripState=null;filmstripButtons=new Map(Array.from(track.children,b=>[b.dataset.id,b]));}
 if(filmstripState===state&&filmstripBusy===busy){if(filmstripActive){filmstripActive.classList.remove('current');filmstripActive.setAttribute('aria-pressed','false');}filmstripActive=filmstripButtons.get(viewerPhoto.id);filmstripActive?.classList.add('current');filmstripActive?.setAttribute('aria-pressed','true');requestAnimationFrame(revealViewerThumbnail);return;}filmstripState=state;filmstripBusy=busy;filmstripActive=filmstripButtons.get(viewerPhoto.id);
 const buttons=filmstripButtons;let kept=0,deleted=0;for(const p of photos){if(p.decision==='keep')kept++;if(p.decision==='delete')deleted++;const button=buttons.get(p.id);button.className='viewerthumb thumb-'+p.decision+(viewerPhoto.id===p.id?' current':'');button.disabled=busy;const dot=button.querySelector('.thumb-decision-dot');dot.hidden=p.decision==='undecided';dot.dataset.decision=p.decision;button.setAttribute('aria-pressed',String(viewerPhoto.id===p.id));button.title=`${p.name} — ${p.decision}`;button.setAttribute('aria-label',`${p.name}, ${p.decision}`);}
 $('viewerchoicecount').textContent=`${kept} / ${photos.length} kept`;$('viewerfilmstrip').setAttribute('aria-label',`${continuous?'Continuous review':'Current burst'}: ${kept} kept, ${deleted} marked Delete, ${photos.length-kept-deleted} undecided`);requestAnimationFrame(revealViewerThumbnail);
}
function updateViewerScore(){if(!viewerPhoto)return;updateViewerFocus();const best=current()&&winner(current());setSuggestedStar($('viewername'),best?.id===viewerPhoto.id);fillScore($('viewerscore'),viewerPhoto,best);$('viewerscore').title=Array.from($('viewerscore').children,n=>n.textContent).join(' · ');}
function updateViewerDecision(){if(!viewerPhoto)return;updateViewerPosition();viewerPhoto=state.groups.flatMap(g=>g.photos).find(p=>p.id===viewerPhoto.id)||viewerPhoto;$('viewerdecision').replaceChildren(decisionSelector(viewerPhoto,true));updateViewerScore();renderViewerFilmstrip();}
function updateViewerPosition(){const photos=reviewPhotos(),i=photos.findIndex(p=>p.id===viewerPhoto?.id);
 const groups=visible();
 if(i>=0)retainViewerPreviews(new Set([photos[i+1],photos[i-1],groups[index+1]?.photos[0],groups[index-1]?.photos[0]].filter(Boolean).map(p=>p.id)));
 $('viewerposition').textContent=`${i+1} / ${photos.length}`;$('viewerprev').disabled=busy||i<=0;$('viewernext').disabled=busy||i>=photos.length-1;for(const [id,direction]of [['viewerprev','Previous'],['viewernext','Next']])$(id).setAttribute('aria-label',`${direction} photo${continuous?'':' in burst'}`); }
// Promote the actual image node so even an in-flight request survives navigation.
const viewerPreviews=new Map();
function viewerPreview(id,priority){
 const img=new Image();
 img.dataset.photoId=id;
 img.dataset.revision=String(state.revision);
 img.fetchPriority=priority;
 img.src='/api/preview/'+id+'?large=1';
 return img;
}
function retainViewerPreviews(ids){
 for(const [id,img] of viewerPreviews){
  if(!ids.has(id)){releaseImage(img);viewerPreviews.delete(id);}
 }
 for(const id of ids){
  if(viewerPreviews.has(id))continue;
  cacheViewerPreview(viewerPreview(id,'low'));
 }
}
function cacheViewerPreview(img){
 const id=img.dataset.photoId;
 viewerPreviews.set(id,img);
 // Eviction cancels decoding. Retry failed previews on navigation.
 img.decode().catch(()=>{if(viewerPreviews.get(id)===img)viewerPreviews.delete(id);});
}
function showViewerPreview(p){
 const old=$('large'),img=viewerPreviews.get(p.id)||viewerPreview(p.id,'high');
 viewerPreviews.delete(p.id);
 old.replaceWith(img);
 if(old.hasAttribute('src')&&old.dataset.full==='0'&&old.dataset.revision===String(state.revision)&&old.dataset.photoId!==p.id&&(!old.complete||old.naturalWidth)){
  cancelDetail(old);
  old.onload=null;
  old.fetchPriority='low';
  cacheViewerPreview(old);
 }else releaseImage(old);
 img.id='large';
 img.fetchPriority='high';
 img.alt=p.name;
 Object.assign(img.dataset,{full:'0',detailLoading:'0',detailError:'0'});
 return img;
}
function openViewer(p,preserveZoom=false){
 if(busy)return;
 const saved=preserveZoom?viewerZoom?.state():undefined;
 if(!$('viewer').open)showFocusArea=false;
 viewerPhoto=p;selectPhoto(p);viewerZoom?.destroy();$('viewerbox').classList.remove('zoomed');
 $('viewerarea').querySelector('.photo-info')?.remove();
 const img=showViewerPreview(p),info=photoInfo(img,p);
 $('viewerarea').append(info);
 img.onload=()=>{if(showInfo)info.refresh();};
 $('viewername').textContent=p.name;updateViewerDecision();
 if(!$('viewer').open)$('viewer').showModal();
 observeGrid();sidebarImages.pause(true);
 viewerZoom=attachZoom($('viewerbox'),$('viewermedia'),img,$('viewerscale'),$('viewerfit'),{saved,pixelWidth:p.width,pixelHeight:p.height,onDetail:()=>requestDetail(p,img,$('viewerscale'))});
}
function navigateGroup(delta){if(busy)return;const target=index+delta,gs=visible();if(target<0||target>=gs.length)return;if($('viewer').open){index=target;activePhotoID=gs[index].photos[0].id;render();}else navigate(target);}
function navigatePhoto(delta){if(busy)return;const photos=reviewPhotos(),id=$('viewer').open?viewerPhoto?.id:activePhotoID,i=photos.findIndex(p=>p.id===id),p=photos[i+delta];if(!p)return;if($('viewer').open)openViewer(p,true);else{selectPhoto(p);document.querySelector(`.card[data-id="${p.id}"]`)?.scrollIntoView({block:'nearest'});}}
$('viewerprev').onclick=()=>navigatePhoto(-1);$('viewernext').onclick=()=>navigatePhoto(1);
$('closeviewer').onclick=()=>$('viewer').close();
$('viewer').addEventListener('close',()=>{if($('viewer').open)return;viewerZoom?.destroy();viewerZoom=null;$('viewerarea').querySelector('.photo-info')?.remove();releaseImage($('large'));retainViewerPreviews(new Set());filmstripImages.clear();filmstripButtons.clear();filmstripActive=null;filmstripState=null;$('viewerfilmstriptrack').replaceChildren();delete $('viewerfilmstriptrack').dataset.photos;sidebarImages.pause(false);gridCards.get(activePhotoID)?.scrollIntoView({block:'nearest'});observeGrid();});
document.addEventListener('keydown',e=>{if(['INPUT','TEXTAREA','SELECT'].includes(document.activeElement.tagName)||document.activeElement.isContentEditable)return;
 const plain=!e.ctrlKey&&!e.metaKey&&!e.altKey;
 const help=$('shortcuts');
 if(plain&&e.key==='/'&&!document.querySelector('dialog[open]:not(#viewer):not(#shortcuts)')){
  e.preventDefault();
  if(!e.repeat){if(help.open)help.close();else help.showModal();}
  return;
 }
 if(document.querySelector('dialog[open]:not(#viewer)'))return;
 if(e.metaKey&&!e.ctrlKey&&!e.altKey&&!e.shiftKey&&e.key==='Backspace'){e.preventDefault();if(!busy&&!e.repeat)trashFocused();return;}if(e.metaKey&&!e.ctrlKey&&!e.altKey&&!e.shiftKey&&['x','c'].includes(e.key.toLowerCase())){e.preventDefault();if(!busy&&!e.repeat)markGroupAndAdvance(e.key.toLowerCase()==='x'?'delete':'keep');return;}if(busy)return;
 if(plain&&e.key.toLowerCase()==='f'&&$('viewer').open){
  e.preventDefault();
  if(!e.repeat){showFocusArea=!showFocusArea;updateViewerFocus();}
  return;
 }
 if(plain&&e.key.toLowerCase()==='i'&&current()){
  e.preventDefault();if(!e.repeat)toggleInfo();return;
 }
 if(!e.ctrlKey&&!e.metaKey&&!e.altKey&&e.key==='Enter'&&!$('viewer').open){const p=current()?.photos.find(p=>p.id===activePhotoID);if(p){e.preventDefault();openViewer(p);}return;}if(!e.ctrlKey&&!e.metaKey&&!e.altKey&&e.key==='0'){e.preventDefault();if($('viewer').open)viewerZoom?.reset();else gridZoom.get(activePhotoID)?.reset();return;}if(!e.ctrlKey&&!e.metaKey&&!e.altKey&&['x','u','c'].includes(e.key.toLowerCase())){e.preventDefault();markCurrent(({x:'delete',u:'undecided',c:'keep'})[e.key.toLowerCase()],e.shiftKey);return;}if(e.key==='ArrowLeft'||e.key==='ArrowRight'){e.preventDefault();const delta=e.key==='ArrowLeft'?-1:1;if(e.shiftKey)navigateGroup(delta);else navigatePhoto(delta);return;}if(e.key==='ArrowUp'||e.key==='ArrowDown'){e.preventDefault();navigateGroup(e.key==='ArrowUp'?-1:1);return;}});
(async()=>{try{const saved=JSON.parse(sessionStorage.getItem('burstpick-view')||'null');const config=await api('config');settings=config.settings;mode=settings.mode;hideComplete=saved?.hideComplete===true;continuous=saved?.continuous===true;const initial=await api('state');if(initial.scanning)return await loadFolder(initial.folder,initial);state=initial;restoreAnalysis();if(state.folder){settings.gap=state.gap;restoreSelection();render();revealPhoto();}else{render();if(config.initialFolder)await loadFolder(config.initialFolder);}}catch(e){message(e.message,true);}})();

// A lightweight revision check fetches photos only after a filesystem rescan.
let checkingFolder=false;
async function checkFolderChanges(){if(checkingFolder||busy||loadingFolder||confirmationPending||$('settings').open||!state.folder)return;checkingFolder=true;try{const change=await api('changes');if(busy||loadingFolder||confirmationPending||change.scanning||change.folder!==state.folder||change.revision===state.revision)return;const next=await api('state');if(busy||loadingFolder||confirmationPending||next.scanning||next.folder!==state.folder||next.revision===state.revision)return;
 const rect=gridCards.get(activePhotoID)?.getBoundingClientRect();
 const previousID=viewerPhoto?.id;
 reconcilePhotos(next);
 renderAfterChange(rect?.bottom>0&&rect.top<innerHeight);
 if($('viewer').open&&viewerPhoto.id===previousID)openViewer(viewerPhoto,true);
}catch{}finally{checkingFolder=false;}}
setInterval(checkFolderChanges,800);
