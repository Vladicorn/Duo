<script setup>
import { ref, computed, nextTick } from "vue";
import Markdown from "./Markdown.vue";
const current=ref("");
const rounds=computed(()=>{
 const list=[];
 for(const job of thread.value){
  let pair;
  const authors=job.Messages.map(m=>m.Author);
  if(job.ID===data.value.active)authors.push(job.Mode==="codex"||job.Step%2?"Codex":"Claude");
  authors.forEach((who,k)=>{
   if(!["Claude","Codex"].includes(who))return;
   const id="msg-"+job.ID+"-"+k;
   if(!pair||who==="Claude"||pair.Codex){
    pair={first:id}; list.push(pair);
   }
   pair[who]=id;
  })
 }
 return list;
});
const roundIndex=computed(()=>{
 const i=rounds.value.findIndex(p=>p.Claude===current.value||p.Codex===current.value);
 return i<0?rounds.value.length-1:i;
});
const pair=computed(()=>rounds.value[roundIndex.value]);
function jump(id){
 const el=document.getElementById(id);
 if(!el)return;
 el.scrollIntoView({block:"start",behavior:"instant"});
 current.value=id;
}
function track(){
 const box=feed.value;
 if(!box)return;
 const y=box.getBoundingClientRect().top+38;
 const bottom=box.scrollTop+box.clientHeight>=box.scrollHeight-2;
 let id;
 for(const el of box.querySelectorAll(".message[data-agent]")){
  if(!bottom&&el.getBoundingClientRect().top>y&&id)break;
  id=el.id;
 }
 current.value=id||"";
}
const data = ref({ jobs: [], projects: [] }),
  project = ref(""),
  chat = ref(0),
  mode = ref("plan"),
  input = ref(""),
  error = ref(""),
  online = ref(false),
  drawer = ref(false),
  diff = ref(""),
  dialog = ref(),
  feed = ref(),
  sending = ref(false);
const cm = ref(localStorage.cm || ""),
  xm = ref(localStorage.xm || ""),
  settings = ref(),
  stats = ref(),
  rows = ref([]),
  period = ref("day");
const fmt = (n) => n.toLocaleString("ru");
function saveModels() {
  cm.value = cm.value.trim();
  xm.value = xm.value.trim();
  localStorage.cm = cm.value;
  localStorage.xm = xm.value;
  settings.value.close();
}
async function usage(scope) {
  period.value = scope;
  const since = new Date().setHours(0, 0, 0, 0) / 1000;
  const q = scope === "chat" ? "chat=" + chat.value : "since=" + since;
  rows.value = await (await fetch("/usage?" + q)).json();
  if (!stats.value.open) stats.value.showModal();
}
const modes = {
  plan: "План вдвоём",
  auto: "Разработка + ревью",
  claude: "Спросить Claude",
  codex: "Спросить Codex",
};
const labels = {
  queued: "В очереди",
  running: "В работе",
  paused: "Пауза",
  done: "Готово",
  approved: "Одобрено",
  error: "Ошибка",
  limit: "Лимит раундов",
  closed: "Остановлено",
};
const items = computed(() =>
  data.value.jobs.filter((j) => j.Project === project.value),
);
const chats = computed(() =>
  [...new Set(items.value.map((j) => j.Chat))].map((id) =>
    items.value.filter((j) => j.Chat === id).at(-1),
  ),
);
const thread = computed(() =>
  items.value.filter((j) => j.Chat === chat.value).reverse(),
);
const last = computed(() => thread.value.at(-1));
const busy = computed(() => ["running", "queued"].includes(last.value?.State));
function select(id) {
  chat.value = id;
  drawer.value = false;
  scroll();
}
async function scroll() {
  await nextTick();
  if (feed.value) feed.value.scrollTop = feed.value.scrollHeight; track();
}
let serial = 0;
async function refresh() {
  const n = ++serial,
    r = await fetch("/state");
  if(r.status===401&&signed.value){events?.close();location.reload()}
 if (!r.ok) throw Error("Ошибка входа");
  const d = await r.json();
  if (n !== serial) return;
  const f = feed.value,
    follow = !f || f.scrollHeight - f.scrollTop - f.clientHeight < 100;
  data.value = d;
  if (!project.value) {
    project.value =
      d.jobs[0]?.Project && d.projects.includes(d.jobs[0].Project)
        ? d.jobs[0].Project
        : d.projects.sort()[0];
    chat.value = chats.value[0]?.Chat || 0;
  }
  if (follow) scroll();
}
import Account from "./Account.vue"
const signed=ref(false),password=ref(""),pin=ref(""),authError=ref(""),waiting=ref(false)
let events
async function start(){
 try{await refresh()}catch{return}
 signed.value=true
 events=new EventSource("/events")
 events.onmessage=()=>{online.value=true;refresh().catch(e=>error.value=e.message)}
 events.onerror=()=>{online.value=false;refresh().catch(()=>{})}
}
async function login(){
 waiting.value=true
 try{
 const r=await fetch("/session",{method:"POST",headers:{"Content-Type":"application/json","X-Duo":"1"},body:JSON.stringify({Password:password.value,Code:pin.value})})
 if(!r.ok)throw Error(r.status===429?await r.text():"Проверь пароль и код. Если код уже использован, дождись нового.")
 password.value=pin.value=authError.value=""
 await start()
 }catch(e){authError.value=e.message}finally{waiting.value=false}
}
async function logout(){
 const r=await fetch("/logout",{method:"POST",headers:{"X-Duo":"1"}})
 if(r.ok||r.status===401)location.reload()
}
start()
async function act(Action) {
  if (sending.value) return;
  sending.value = true;
  error.value = "";
  try {
    const r = await fetch("/action", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Duo": "1" },
      body: JSON.stringify({
        ClaudeModel: cm.value,
        CodexModel: xm.value,
        Action,
        Project: project.value,
        Mode: mode.value,
        Text: input.value,
        Chat: chat.value,
        ID: last.value?.ID,
      }),
    });
    if (!r.ok) throw Error(await r.text());
    await refresh();
    if (Action === "send") {
      input.value = "";
      if (!chat.value) chat.value = items.value[0].Chat;
      scroll();
    }
  } catch (e) {
    error.value = e.message;
  } finally {
    sending.value = false;
  }
}
async function showDiff() {
  const r = await fetch("/diff?project=" + encodeURIComponent(project.value));
  diff.value = (await r.text()) || "Рабочее дерево чистое";
  dialog.value.showModal();
}
function clock(t) {
  return new Date(t * 1000).toLocaleTimeString("ru", {
    hour: "2-digit",
    minute: "2-digit",
  });
}
</script>
<template>
  <div v-if="!signed" class="entry"><form @submit.prevent="login">
<h2><i>∕∕</i> Duo</h2><h3>Вход в рабочую комнату</h3>
<input autocomplete="username" value="duo" readonly aria-label="Логин">
<input v-model="password" type="password" required autocomplete="current-password" placeholder="Пароль">
<input v-model="pin" required autocomplete="one-time-code" inputmode="numeric" pattern="[0-9]{6}" placeholder="Код из приложения">
<p class="error">{{authError}}</p><button class="send" :disabled="waiting">Войти →</button></form></div>
<div v-else class="layout">
    <div v-if="drawer" class="veil" @click="drawer = false"></div>
    <aside :class="{ open: drawer }">
      <h2><i>∕∕</i> Duo</h2>
      <small>Репозиторий</small>
      <select v-model="project" @change="select(0)">
        <option v-for="p in data.projects" :key="p">{{ p }}</option>
      </select>
      <button class="new" @click="select(0)">＋ Новый диалог</button>
      <small>Диалоги</small>
      <nav>
        <button
          v-for="j in chats"
          :key="j.Chat"
          :class="{ selected: j.Chat === chat }"
          @click="select(j.Chat)"
        >
          {{ j.Messages[0].Text }}
        </button>
      </nav>
      <Account :project="project"/><button @click="logout">Выйти на всех устройствах</button><footer>
        {{ online ? "● На связи" : "○ Подключение…" }} · В очереди
        {{ data.jobs.filter((j) => j.State === "queued").length }}
      </footer>
    </aside>
    <main>
      <header>
        <button class="mobile" @click="drawer = true">☰</button
        ><strong>{{ project }}</strong
        ><span>{{ labels[last?.State] || "Новый диалог" }}</span
        ><button class="usage" @click="usage(chat ? 'chat' : 'day')">
          Usage</button
        ><button @click="showDiff">± Git diff</button>
      </header>
      <div v-if="pair" class="jumpbar" aria-label="Переходы по ответам">
<button aria-label="Предыдущая пара" :disabled="!roundIndex" @click="jump(rounds[roundIndex-1].first)">‹</button>
<span>{{roundIndex+1}} / {{rounds.length}}</span>
<button aria-label="Следующая пара" :disabled="roundIndex===rounds.length-1" @click="jump(rounds[roundIndex+1].first)">›</button>
<button class="answer" :disabled="!pair.Claude" :aria-pressed="!!pair.Claude&&current===pair.Claude" @click="jump(pair.Claude)">Ответ</button>
<button class="review" :disabled="!pair.Codex" :aria-pressed="!!pair.Codex&&current===pair.Codex" @click="jump(pair.Codex)">Ревью</button>
<button aria-label="К последнему сообщению" @click="scroll">↓</button>
</div>
<section ref="feed" @scroll.passive="track">
        <div v-if="!thread.length" class="intro">
          <small>Claude &nbsp; / &nbsp; Codex</small>
          <h1>Что обсудим?</h1>
          <p>
            Опиши задачу. Claude предложит план, а Codex проверит его. Для
            правок выбери «Разработка + ревью».
          </p>
          <button
            @click="
              input =
                'Изучи структуру проекта и предложи план улучшений. С чего стоит начать?';
              mode = 'plan';
            "
          >
            Обсудить архитектуру ↗
          </button>
          <button
            @click="
              input =
                'Проверь текущие изменения в Git. Укажи ошибки и риски с привязкой к строкам.';
              mode = 'codex';
            "
          >
            Проверить изменения ↗
          </button>
        </div>
        <article v-for="j in thread" :key="j.ID">
          <div v-for="(m, k) in j.Messages" :key="k" :id="'msg-'+j.ID+'-'+k" :data-agent="['Claude','Codex'].includes(m.Author)?m.Author:null" class="message">
            <b :class="m.Author">{{ m.Author }}</b><time
              >{{ clock(m.At) }}
              {{ k === 0 ? " · " + modes[j.Mode] : "" }}</time
            >
            <p v-if="m.Author==='Go'">{{m.Text}}</p><Markdown v-else :text="m.Text"/>
            <time v-if="m.Known || m.Model"
              >{{ m.Model || "Модель CLI" }} ·
              {{
                m.Known
                  ? fmt(m.Input + m.Output) + " токенов"
                  : "нет статистики"
              }}</time
            >
          </div>
          <div v-if="j.ID === data.active" class="message" data-agent="draft" :id="'msg-'+j.ID+'-'+j.Messages.length">
            <b
              >{{ j.Mode === "codex" || j.Step % 2 ? "Codex" : "Claude" }} ·
              работает…</b
            >
            <Markdown :text="data.draft"/>
          </div>
          <strong v-if="j.State === 'approved'" class="Codex"
            >✓ Codex одобрил изменения</strong
          >
          <p class="error" v-if="j.Error">{{ j.Error }}</p>
        </article>
      </section>
      <form @submit.prevent="act('send')">
        <p class="error" v-if="error">{{ error }}</p>
        <button type="button" class="models" @click="settings.showModal()">
          Claude · {{ cm || "CLI" }} &nbsp; / &nbsp; Codex ·
          {{ xm || "CLI" }} &nbsp; ▾
        </button>
        <div class="compose">
          <textarea
            v-model="input"
            placeholder="Сообщение в диалог…"
            rows="3"
            @keydown.ctrl.enter.prevent="!busy && input.trim() && act('send')"
          ></textarea>
          <div class="row">
            <select v-model="mode">
              <option v-for="(v, k) in modes" :value="k" :key="k">
                {{ v }}
              </option>
            </select>
            <button v-if="busy" type="button" @click.prevent="act('stop')">
              ■ Стоп
            </button>
            <button
              v-else-if="
                ['paused', 'error'].includes(last?.State) && !input.trim()
              "
              type="button"
              @click.prevent="act('resume')"
            >
              Продолжить
            </button>
            <button
              v-else
              class="send"
              :disabled="!input.trim() || sending || !online"
            >
              Отправить ↑
            </button>
          </div>
        </div>
      </form>
    </main>
    <dialog ref="settings" class="panel">
      <form @submit.prevent="saveModels">
        <h3>Модели</h3>
        <label
          >Claude<input
            list="claudes"
            v-model="cm"
            placeholder="По умолчанию в CLI"
            maxlength="100"
        /></label>
        <datalist id="claudes">
          <option>sonnet</option>
          <option>opus</option>
          <option>haiku</option>
        </datalist>
        <label
          >Codex<input
            list="codexes"
            v-model="xm"
            placeholder="По умолчанию в CLI"
            maxlength="100"
        /></label>
        <datalist id="codexes">
          <option>gpt-5.4</option>
          <option>gpt-5.3-codex</option>
        </datalist>
        <p>
          Введи ID доступной модели или оставь поле пустым. Подсказки — примеры.
          Выбор действует со следующей отправки или продолжения.
        </p>
        <button type="button" @click="cm = xm = ''">Сбросить</button
        ><button class="send">Сохранить</button>
      </form>
    </dialog>
    <dialog ref="stats" class="panel">
      <header>Usage<button @click="stats.close()">Закрыть ×</button></header>
      <div class="pad">
        <button
          :class="{ selected: period === 'chat' }"
          :disabled="!chat"
          @click="usage('chat')"
        >
          Диалог
        </button>
        <button :class="{ selected: period === 'day' }" @click="usage('day')">
          Сегодня · все проекты
        </button>
        <h2>
          {{ fmt(rows.reduce((n, r) => n + r.Input + r.Output, 0)) }} токенов
        </h2>
        <div class="meter" v-for="r in rows" :key="r.Who + r.Model">
          <b :class="r.Who">{{ r.Who }}</b> · {{ r.Model || "Модель CLI" }}
          <p>
            Вход {{ fmt(r.Input) }} · Выход {{ fmt(r.Output) }}<br />Из входа в
            кэше {{ fmt(r.Cache) }} · Вызовы {{ r.Calls }}
          </p>
        </div>
        <p>
          Учтены только вызовы Duo, для которых CLI вернул статистику. Лимиты
          подписок здесь не отображаются.
        </p>
      </div>
    </dialog>
    <dialog ref="dialog">
      <header>
        Изменения · {{ project
        }}<button @click="dialog.close()">Закрыть ×</button>
      </header>
      <pre>{{ diff }}</pre>
    </dialog>
  </div>
</template>
<style>
* {
  box-sizing: border-box;
}
body,
h2 {
  margin: 0;
}
body,
button,
textarea,
select {
  font: 15px/1.5 system-ui;
  color: #222826;
}
button,
select {
  cursor: pointer;
  background: none;
  border: 0;
  padding: 8px 12px;
  border-radius: 5px;
}
button:hover,
.selected {
  background: #e2e7e4;
}
button:disabled {
  opacity: 0.5;
}
.layout {
  height: 100dvh;
  display: flex;
}
aside {
  width: 262px;
  background: #f3f5f3;
  padding: 24px 15px;
  display: flex;
  flex-direction: column;
  border-right: 1px solid #dde3df;
}
i {
  color: #078363;
}
h2 {
  padding: 0 10px 28px;
  font-weight: 680;
  letter-spacing: -1px;
  font-size: 25px;
}
small,
footer,
time,
header span {
  font-size: 12px;
  color: #727b77;
}
small {
  font-weight: 600;
  letter-spacing: 1px;
  text-transform: uppercase;
  padding: 6px 10px;
}
aside select {
  font-weight: 600;
}
.new {
  border: 1px solid #cdd5d0;
  margin: 16px 0 25px;
}
nav {
  overflow: auto;
  flex: 1;
}
nav button {
  width: 100%;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  text-align: left;
  font-size: 14px;
}
footer {
  padding: 14px 8px 0;
  color: #177255;
}
main {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-width: 0;
}
header,
.row {
  display: flex;
  align-items: center;
  gap: 12px;
}
header {
  padding: 10px 22px;
  border-bottom: 1px solid #e5e8e6;
}
header button:last-child,
.row button {
  margin-left: auto;
}
section {
  overflow-y: auto;
  flex: 1;
}
article,
form,
.intro {
  width: min(100%, 810px);
  margin: auto;
  padding: 0 24px;
}
article {
  padding-bottom: 15px;
}
.intro {
  margin-top: 12vh;
}
.intro small {
  padding: 0;
  color: #077655;
}
h1 {
  font-size: clamp(32px, 5vw, 46px);
  letter-spacing: -1.7px;
  margin: 8px 0;
}
.intro p {
  color: #636c67;
  max-width: 510px;
  margin-bottom: 28px;
}
.intro button {
  border: 1px solid #dae0dc;
  margin: 0 8px 8px 0;
  font-size: 14px;
}
.message {
  padding-top: 24px;
}
.message p,
.error {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  margin: 8px 0;
  line-height: 1.65;
}
.Claude {
  color: #ba512a;
}
.Codex {
  color: #087358;
}
time {
  margin-left: 12px;
}
.error {
  color: #a33427;
}
form {
  padding-bottom: 22px;
}
.compose {
  border: 1px solid #cbd3ce;
  box-shadow: 0 3px 16px #2033270b;
  border-radius: 9px;
  padding: 10px;
}
textarea {
  width: 100%;
  resize: none;
  padding: 5px;
  font-size: 16px;
  border: 0;
  outline: none;
}
.compose:focus-within {
  border-color: #608675;
}
.row select,
.row button {
  font-size: 13px;
}
.send,
.send:hover {
  background: #10684f;
  color: white;
}
dialog {
  border: 0;
  padding: 0;
  width: min(94vw, 1000px);
}
dialog::backdrop,
.veil {
  background: #18241f66;
}
pre {
  padding: 18px;
  overflow: auto;
  max-height: 70vh;
  font-size: 13px;
}
.mobile {
  display: none;
}
@media (max-width: 700px) {
  aside {
    display: none;
  }
  aside.open {
    display: flex;
    position: fixed;
    inset: 0 auto 0 0;
    z-index: 3;
  }
  .veil {
    position: fixed;
    inset: 0;
    z-index: 2;
  }
  .mobile {
    display: block;
  }
  header {
    padding: 8px;
    gap: 4px;
  }
  header strong {
    max-width: 30vw;
    text-overflow: ellipsis;
    overflow: hidden;
  }
  article,
  form,
  .intro {
    padding-left: 14px;
    padding-right: 14px;
  }
  form {
    padding-bottom: 12px;
  }
  .row {
    gap: 0;
  }
  .row select {
    max-width: 60%;
    padding: 5px;
  }
  .row button {
    padding: 9px;
  }
  .intro {
    margin-top: 7vh;
  }
}
.panel {
  width: min(94vw, 490px);
  border-radius: 10px;
}
.panel input {
  display: block;
  width: 100%;
  font: 16px system-ui;
  padding: 10px;
  border: 1px solid #bbc9c1;
  margin: 5px 0 14px;
}
.panel p {
  font-size: 14px;
  color: #626c66;
}
.pad {
  padding: 16px;
}
.pad h2 {
  padding: 18px 0;
}
.meter {
  border-top: 1px solid #ddd;
  padding-top: 10px;
}
.models {
  font-size: 13px;
  color: #58635f;
  max-width: 100%;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.usage {
  margin-left: auto;
}
header .usage + button {
  margin-left: 0;
}
header span {
  white-space: nowrap;
}
header strong {
  overflow: hidden;
  text-overflow: ellipsis;
}
header button {
  white-space: nowrap;
}
@media (max-width: 500px) {
  header button {
    padding: 8px 6px;
    font-size: 13px;
  }
  header strong {
    max-width: 21vw;
  }
  header span {
    font-size: 11px;
  }
}
.jumpbar{display:flex;align-items:center;justify-content:center;gap:6px;border-bottom:1px solid #e3eae6;padding:3px 0}
.jumpbar span{font-size:12px;font-variant-numeric:tabular-nums;color:#606b65;white-space:nowrap}
.jumpbar button{padding:4px 10px;min-height:36px;font-size:19px}
.jumpbar button:disabled{opacity:.32;cursor:default}
.jumpbar .answer,.jumpbar .review{font-size:14px;font-weight:600}
.answer{color:#a44824}.review{color:#00674d}
.answer[aria-pressed=true]{background:#fff1e9}.review[aria-pressed=true]{background:#e5f4ee}
@media(max-width:410px){.jumpbar{gap:1px}.jumpbar button{padding:4px 8px}}
.entry{display:grid;place-items:center;min-height:100dvh;background:#f4f7f5}.entry form{max-width:395px;padding:32px;background:white;border:1px solid #dce5df}.entry h2{padding:0}.entry input{font:16px system-ui;width:100%;padding:12px;margin-top:10px;border-radius:4px;border:1px solid #d4dcd5}.entry button{width:100%}aside>button{font-size:14px}
</style>
