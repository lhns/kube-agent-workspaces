// random setups, changes in the sandbox and crashes: what the sandbox wrote or deleted stays; what it left alone is as in the setup
const cp=require("child_process"),fs=require("fs"),p=require("path"); let x=+process.argv[2]||1; const r=n=>(x=x*48271%2147483647)%n;
const H="/tmp/rh"+x,paths=["a","b/c","b/d/e","l","f/g"]; const read=f=>{try{const s=fs.lstatSync(f);return s.isSymbolicLink()?"->"+fs.readlinkSync(f):s.isFile()?fs.readFileSync(f,"utf8"):undefined}catch{}}; let runs=0,crashes=0,wrong=0;
for(let q=0;q<(+process.argv[3]||60);q++){ fs.rmSync(H,{recursive:true,force:true});fs.mkdirSync(H); const own={}; let files={}; const log=[];
 for(let k=0;k<7;k++){ files={}; if(r(5))for(const f of paths)if(r(3))files[f]=f==="l"?{link:r(2)?"a":"b"}:{content:"s"+r(3)};
  fs.writeFileSync(H+".json",JSON.stringify({files})); const env={...process.env,HOME:H,SETUP_FILE:H+".json"};
  if(!r(2)){env.CRASH=1+r(12);if(cp.spawnSync("node",["/tmp/helper.js","once"],{env}).signal)crashes++;delete env.CRASH}
  const o=cp.spawnSync("node",["/tmp/helper.js","once"],{env,encoding:"utf8"}); runs++; log.push(JSON.stringify(files),(o.stdout+o.stderr).trim().slice(0,300));
  for(const f of paths){ const now=read(p.join(H,f)),w=files[f]&&(files[f].content??"->"+files[f].link); const want=f in own?own[f]:w; if(f in own&&own[f]===undefined&&w===undefined)delete own[f];
   if(now!==want){wrong++;if(wrong<4)console.log("WRONG",f,"is",now,"expected",want,log)} }
  if(r(2)){const f=paths[r(5)],n=r(3)?"own"+r(99):undefined,h=p.join(H,f); const had=read(h); if(n===undefined){ if(had!==undefined){const e=JSON.parse(read(H+"/.kaw/setup/record.json")||"{}").paths?.[f];fs.rmSync(h);if(e)own[f]=undefined;else delete own[f]} } else {fs.rmSync(h,{force:true});fs.mkdirSync(p.dirname(h),{recursive:true});fs.writeFileSync(h,n);own[f]=n} log.push("sandbox: "+f+"="+n)} } }
console.log({runs,crashes,wrong});
