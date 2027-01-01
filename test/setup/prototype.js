// PROTOTYPE of the trials, not product code.
// helper.js once: lays the files out and ends. helper.js serve: follows the setup, runs the script, answers on a port.
"use strict";
const fs=require("fs"),p=require("path"),cp=require("child_process"),crypto=require("crypto");
const H=process.env.HOME,S=p.join(H,".kaw/setup"),R=p.join(S,"record.json"),SRC=process.env.SETUP_FILE||"/etc/kaw/setup/setup.json",GONE="absent",OTHER="other";
let steps=0; const step=()=>{ if(process.env.CRASH&&++steps==process.env.CRASH)process.kill(process.pid,"SIGKILL") }; // the trials' crash
const hash=v=>v?crypto.createHash("sha256").update(v.link!==undefined?"l"+v.link:(v.executable?"x":"f")+v.content).digest("hex").slice(0,16):GONE;
const stat=f=>{try{return fs.lstatSync(f)}catch(e){if(["ENOENT","ENOTDIR"].includes(e.code))return;throw e}};
const hollow=f=>fs.readdirSync(f,{withFileTypes:true}).every(e=>e.isDirectory()&&hollow(p.join(f,e.name))); // folders with nothing in them
const look=path=>{const f=p.join(H,path),s=stat(f); if(!s||(s.isDirectory()&&hollow(f)))return GONE; if(s.isSymbolicLink())return hash({link:fs.readlinkSync(f)}); if(!s.isFile())return OTHER; return hash({content:fs.readFileSync(f),executable:!!(s.mode&0o100)})};
function place(f,make){ fs.mkdirSync(S,{recursive:true}); const t=p.join(S,"new"); fs.rmSync(t,{force:true}); try{make(t); step(); fs.renameSync(t,f)}catch(e){fs.rmSync(t,{force:true});throw e} step() }
let rec={paths:{}}; try{rec=JSON.parse(fs.readFileSync(R,"utf8"))}catch{}
const save=()=>place(R,t=>{const d=fs.openSync(t,"w",0o600);try{fs.writeSync(d,JSON.stringify(rec));fs.fsyncSync(d)}finally{fs.closeSync(d)}});
function write(path,v){ const f=p.join(H,path);
  if(!v){fs.rmSync(f,{force:true});step();for(let d=p.dirname(f);d!==H;d=p.dirname(d))try{fs.rmdirSync(d)}catch{break} return}
  fs.mkdirSync(p.dirname(f),{recursive:true}); if(stat(f)?.isDirectory())fs.rmSync(f,{recursive:true}); place(f,t=>v.link!==undefined?fs.symlinkSync(p.relative(p.dirname(f),p.join(H,v.link)),t):fs.writeFileSync(t,v.content,{mode:v.executable?0o755:0o644})) }
const shown=(path,v)=>v&&v.link!==undefined?{link:p.relative(p.dirname(p.join(H,path)),p.join(H,v.link))}:v;
let setup={files:{},script:""},kept=[],full=false;
// Puts the paths where they are wanted, given that the home is ours there.
function put(list){ for(const[path,,was,next]of list)rec.paths[path]={was,next}; 
  try{save()}catch(e){ if(e.code!=="ENOSPC")throw e; full=true; if(!list.every(([,v])=>!v))return } // taking away needs no room
  for(const[path,v,,next]of list)try{write(path,v); if(v)rec.paths[path]={next}; else delete rec.paths[path]}catch(e){ if(["ENOSPC","EDQUOT"].includes(e.code))full=true; else kept.push({path,why:"blocked"}) }
  try{save()}catch(e){ if(e.code!=="ENOSPC")throw e; full=true } }
function lay(){ kept=[];full=false; const want=path=>Object.hasOwn(setup.files,path)?setup.files[path]:undefined;
  const pass=paths=>{const todo=[]; for(const path of paths){ const v=want(path),d=hash(shown(path,v)),h=look(path),e=rec.paths[path];
    if(h===d){ if(e&&(e.next!==d||"was"in e||d===GONE)){if(d===GONE)delete rec.paths[path];else rec.paths[path]={next:d};dirty=true} continue }
    if(h===OTHER){kept.push({path,why:"blocked"});continue}
    if(e?h===e.next||h===e.was:h===GONE){todo.push([path,v,h,d]);continue}
    if(e&&!("was"in e)&&e.next===d)continue;
    kept.push({path,why:!e?"there":h===GONE?"deleted":"changed",seen:h}) } if(todo.length){put(todo);dirty=false} };
  let dirty=false; pass(Object.keys(rec.paths).filter(x=>!want(x)).sort().reverse()); pass(Object.keys(setup.files).sort()); if(dirty)try{save()}catch{full=true} return {kept,full} }
function replace(path,seen){ const h=look(path); if(h!==seen||h===OTHER)return false;
  if(h!==GONE){const a=p.join(S,"replaced",path);fs.mkdirSync(p.dirname(a),{recursive:true});fs.rmSync(a,{force:true});fs.cpSync(p.join(H,path),a,{verbatimSymlinks:true})}
  const v=setup.files[path]; rec.paths[path]={next:h}; put([[path,v,h,hash(shown(path,v))]]); lay(); return true }
const load=()=>{const t=fs.readFileSync(SRC,"utf8");setup={files:{},script:"",...JSON.parse(t)};return t};
module.exports={lay,replace};
// The script: runs when its text differs from the one last begun here. An empty setup has none, so switching on begins it.
let child,tail="",dead;
const mark=s=>{rec.script=s;try{save()}catch{}};
const stop=()=>{ if(child){const c=child;child=undefined;dead=c;try{process.kill(-c.pid,"SIGKILL")}catch{}} };
function begin(){ stop(); const text=hash({content:setup.script}),since=Date.now(); tail=""; mark({text,state:"running",since});
  const c=child=cp.spawn("/usr/bin/nice",["-n","19","/bin/bash","-c",setup.script],{detached:true,cwd:H,stdio:["ignore","pipe","pipe"],env:{...process.env,PATH:process.env.KAW_PATH||process.env.PATH}});
  const add=d=>{if(child===c)tail=(tail+d).slice(-16384)}; c.stdout.on("data",add);c.stderr.on("data",add);
  c.on("exit",(code,signal)=>{ if(child!==c)return; setTimeout(()=>{ if(child!==c)return; child=undefined; mark({text,state:code===0?"done":signal==="SIGKILL"||code===137?"killed":"failed",since,seconds:Math.round((Date.now()-since)/1000),output:tail}) },100) }) }
function script(){ const text=setup.script?hash({content:setup.script}):undefined; if(rec.script?.text===text)return; if(text)begin(); else{stop();delete rec.script;try{save()}catch{}} }
if(require.main===module){ const mode=process.argv[2];
  if(mode==="once"){ const t=Date.now(); load(); console.log(JSON.stringify(lay()),Date.now()-t+"ms") }
  if(mode==="replace"){ load(); console.log(replace(process.argv[3],process.argv[4]),JSON.stringify(lay())) }
  if(mode==="serve"){ if(rec.script?.state==="running")mark({...rec.script,state:"interrupted"}); let last;
    const look2=()=>{try{const t=fs.readFileSync(SRC,"utf8"); if(t!==last||full){load();last=t;lay();script()}}catch(e){console.error("setup:",e.message)}}; look2(); setInterval(look2,1000);
    require("http").createServer((q,a)=>{ const u=new URL(q.url,"http://x"); let r={version:setup.version,kept,full,script:{...rec.script,...(child&&{output:tail})}};
      if(q.method==="POST"&&u.pathname==="/setup/run")r=setup.script&&u.searchParams.get("version")===setup.version?(begin(),{ok:true}):{ok:false};
      if(q.method==="POST"&&u.pathname==="/setup/replace")r={ok:replace(u.searchParams.get("path"),u.searchParams.get("seen"))};
      a.end(JSON.stringify(r)) }).listen(3776) } }
