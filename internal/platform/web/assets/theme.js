const theme=()=>{const root=document.documentElement;
root.dataset.theme=localStorage.getItem('studio-theme')||(matchMedia('(prefers-color-scheme: dark)').matches?'dark':'light');
const b=document.getElementById('theme');if(b)b.textContent=root.dataset.theme==='dark'?'☀ Claro':'☾ Escuro'};
theme();addEventListener("DOMContentLoaded",theme);
document.addEventListener('htmx:afterSwap',theme);
document.addEventListener('click',e=>{
const side=document.getElementById('side');
if(e.target.id==='theme'&&!e.target.onclick){localStorage.setItem('studio-theme',document.documentElement.dataset.theme==='dark'?'light':'dark');theme()}
if(e.target.id==='toggle'){side.hidden=!side.hidden;e.target.setAttribute('aria-expanded',String(!side.hidden))}
if(e.target.id==='clear'){const filter=document.getElementById('filter');filter.value='';filter.dispatchEvent(new Event('change',{bubbles:true}));filter.focus()}
});
document.addEventListener('change',e=>{
if(e.target.id!=='filter')return;
let count=0;
for(const row of document.querySelectorAll('tbody tr')){row.hidden=!!e.target.value&&row.cells[3].textContent!==e.target.value;if(!row.hidden)count++}
document.getElementById('empty').hidden=count>0
});
