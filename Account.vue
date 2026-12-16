<script setup>
import {ref,onUnmounted} from 'vue'
const props=defineProps({project:String})
const dlg=ref(),role=ref("Claude"),info=ref({}),msg=ref(""),pending=ref(false),value=ref(""),code=ref(""),notes=ref("")
let timer
onUnmounted(()=>clearTimeout(timer))
async function send(op){
 if(pending.value)return
 clearTimeout(timer)
 let confirmText=""
 if(op==="commit"||op==="push"){
 const expected=op==="push"?"PUSH "+info.value.Code:"COMMIT"
 confirmText=prompt((op==="push"?"Отправить "+info.value.Value+" в "+info.value.Code:"Включить в коммит ВСЕ изменения, включая новые файлы")+"? Введите "+expected)
 if(confirmText!==expected)return
 }
 if(["pull","logout","clone","switch"].includes(op)&&!confirm("Выполнить "+op+" для "+props.project+"?"))return
 pending.value=true;msg.value=""
 try{
 const r=await fetch("/control",{method:"POST",headers:{"Content-Type":"application/json","X-Duo":"1"},body:JSON.stringify({Op:op,Project:props.project,Who:role.value,Value:op==="push"?info.value.Value:value.value,Confirm:confirmText,Code:code.value})})
 if(op==="code")code.value=""
 if(!r.ok)throw Error(await r.text())
 const a=await r.json()
 if(role.value==="Git"&&op!=="status"){
 notes.value=a.Result||"Готово";value.value=""
 timer=setTimeout(()=>send("status"),100)
 }else{
 info.value=a
 if(a.Busy&&dlg.value.open)timer=setTimeout(()=>send("status"),2200)
 }
 }catch(e){msg.value=e.message}finally{pending.value=false}
}
function open(name){
 role.value=name;notes.value=value.value=code.value="";info.value={}
 if(!dlg.value.open)dlg.value.showModal()
 send("status")
}
function reset(){clearTimeout(timer);info.value={};code.value=notes.value=""}
</script>
<template>
<button @click="open('Claude')">Агенты и Git ↗</button>
<dialog ref="dlg" class="panel account" @close="reset">
<header><strong>{{project}}</strong><button @click="dlg.close()">Закрыть ×</button></header>
<div class="pad">
<button v-for="name in ['Claude','Codex','Git']" :disabled="pending" :key="name" :class="{selected:name===role}" @click="open(name)">{{name}}</button>
<p class="error" v-if="msg">{{msg}}</p>
<template v-if="role!=='Git'">
<h3>{{ info.Busy?'Ожидается подтверждение':info.OK?'Подключён':pending?'Проверяем…':'Нет подключения' }}</h3>
<p>{{info.Result}}</p>
<template v-if="info.Busy">
<p v-if="info.Link"><a :href="info.Link" target="_blank" rel="noreferrer noopener">Открыть страницу входа {{role}} ↗</a></p>
<strong v-if="info.Code">{{info.Code}}</strong>
<template v-if="role==='Claude'"><input v-model="code" autocomplete="off" type="password" placeholder="Одноразовый код, если его выдал Claude"><button :disabled="!code||pending" class="send" @click="send('code')">Подтвердить</button></template>
<button :disabled="pending" @click="send('cancel')">Отменить</button>
</template>
<template v-else><button :disabled="pending" class="send" @click="send(info.OK?'logout':'login')">{{info.OK?'Отключить':'Войти через '+role}}</button><button :disabled="pending" @click="send('status')">Проверить</button></template>
<p>Пароль провайдера вводи только на его сайте. Не передавай никому код подключения. Вход действует для текущего проекта.</p>
</template>
<template v-else>
<pre>{{info.Result}}</pre>
<pre v-if="notes">{{notes}}</pre>
<button :disabled="pending" @click="send('key')">Показать SSH-ключ</button>
<input v-model="value" placeholder="URL, ветка или текст коммита">
<button v-for="(title,k) in {clone:'Импорт',branch:'Новая ветка',switch:'Перейти',commit:'Коммит',pull:'Pull',push:'Push',status:'Обновить'}" :disabled="pending" :key="k" @click="send(k)">{{title}}</button>
<p>Импорт в пустой проект по HTTPS или SSH. Ветки main и master защищены от push. Перед коммитом проверь Git diff и новые файлы.</p>
</template></div></dialog>
</template>
<style>.account pre{font:13px/1.5 monospace;white-space:pre-wrap;overflow-wrap:anywhere;background:#f2f6f3;padding:10px;max-height:24vh}.account a{color:#116950}.account input{margin-top:12px}.account .error{color:#a33427}</style>
