package main

const pageHTML = `<!DOCTYPE html>
<html lang="ar" dir="rtl"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Ym_Bridge — تبادل نصوص</title>
<style>
body{font-family:system-ui,Tahoma,sans-serif;background:#10131a;color:#eef;margin:0;padding:16px;max-width:760px;margin-inline:auto}
h1{font-size:22px} .card{background:#1a1f2b;border-radius:14px;padding:14px;margin:12px 0}
textarea{width:100%;box-sizing:border-box;background:#0d1017;color:#eef;border:1px solid #334;border-radius:10px;padding:10px;font-size:16px}
button{background:#4f7cff;color:#fff;border:0;border-radius:10px;padding:9px 16px;font-size:15px;cursor:pointer}
button.ghost{background:#2a3040} .note{white-space:pre-wrap;word-break:break-word;font-size:16px}
.meta{color:#9aa;font-size:12px;margin-bottom:6px} .row{display:flex;gap:8px;flex-wrap:wrap;margin-top:8px}
#status{color:#8f8} img.qr{background:#fff;padding:8px;border-radius:12px}
</style></head><body>
<h1>🌉 Ym_Bridge — تبادل نصوص مع الموبايل</h1>
<div class="card"><div id="status">بيتصل…</div>
<p>افتح تطبيق Ym_Bridge على الموبايل ودوس <b>«📷 مسح QR من اللاب»</b> ووجّه الكاميرا للكود ده، هيتصل لوحده من غير ما تكتب أي عنوان:</p>
<img class="qr" id="qr" src="/qr.png" width="220" height="220" alt="QR">
<p>كود الربط: <b>__CODE__</b></p>
<div id="addrs" class="meta">عناوين اللاب على الشبكة بتتحمل…</div></div>
<div class="card"><textarea id="input" rows="3" placeholder="اكتب أو الصق النص هنا…"></textarea>
<div class="row"><button onclick="send()">إرسال للموبايل 📤</button>
<button class="ghost" onclick="clearAll()">حذف السجل كله 🗑</button></div></div>
<div id="list"></div>
<script>
let ws, notes=[];
function connect(){
  ws=new WebSocket('ws://'+location.host+'/ws');
  ws.onopen=()=>ws.send(JSON.stringify({type:'hello',code:'__CODE__'}));
  ws.onmessage=e=>{const m=JSON.parse(e.data);
    if(m.type==='auth')document.getElementById('status').textContent=m.ok?'متصل ✅':'كود غلط ❌';
    if(m.type==='sync'){notes=m.notes||[];render();}};
  ws.onclose=()=>{document.getElementById('status').textContent='انقطع، بعيد الاتصال…';setTimeout(connect,1500);};
}
function esc(s){const d=document.createElement('div');d.textContent=s;return d.innerHTML;}
function render(){
  document.getElementById('list').innerHTML=notes.map(n=>
   '<div class="card"><div class="meta">'+(n.pinned?'📌 ':'')+(n.from==='phone'?'📱 من الموبايل':'💻 من اللاب')+
   ' — '+new Date(n.time).toLocaleString('ar-EG')+'</div><div class="note">'+esc(n.kind==='file' ? '📎 '+n.fileName+' ('+Math.round(n.size/1024)+' KB)' : n.text)+'</div>'+
   '<div class="row"><button onclick="copyNote(\''+n.id+'\')">نسخ 📋</button>'+
   '<button class="ghost" onclick="act(\'pin\',\''+n.id+'\')">'+(n.pinned?'إلغاء التثبيت':'تثبيت 📌')+'</button>'+
   '<button class="ghost" onclick="act(\'delete\',\''+n.id+'\')">حذف 🗑</button></div></div>').join('')
   ||'<div class="card">مفيش نصوص لسه</div>';
}
function send(){const t=document.getElementById('input').value.trim();if(!t)return;
  ws.send(JSON.stringify({type:'add',note:{text:t,from:'laptop'}}));
  document.getElementById('input').value='';}
function act(type,id){ws.send(JSON.stringify({type:type,id:id}));}
function clearAll(){if(confirm('حذف السجل كله؟'))ws.send(JSON.stringify({type:'clear'}));}
function copyNote(id){const n=notes.find(x=>x.id===id);if(n)navigator.clipboard.writeText(n.text);}
connect();
// Keep QR + address list fresh: connecting the hotspot after starting
// Ym_Bridge (or an IP change) updates them without restarting anything.
let lastPair='';
async function refreshInfo(){
  try{
    const info=await (await fetch('/info.json')).json();
    if(info.pair!==lastPair){
      lastPair=info.pair;
      document.getElementById('qr').src='/qr.png?t='+Date.now();
    }
    document.getElementById('addrs').innerHTML=
      'عناوين اللاب المرشحة (الأرجح الأول، والـQR شايلهم كلهم والموبايل بيجربهم لحد ما يتصل):<br>'+
      info.hosts.map((h,i)=>'<span dir="ltr">'+esc(h.ip)+':'+info.port+'</span> — '+esc(h.iface)+(i===0?' ⭐ الأرجح':'')).join('<br>');
  }catch(e){}
}
refreshInfo(); setInterval(refreshInfo,4000);
</script></body></html>`
