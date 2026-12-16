<script>
import MarkdownIt from "markdown-it";
const md = new MarkdownIt({html:false,breaks:true}).disable("image");
md.validateLink = url => /^https?:\/\//i.test(url);
md.renderer.rules.link_open=(tokens, i, opts, env, renderer)=>{
 tokens[i].attrSet("target","_blank");
 tokens[i].attrSet("rel","noopener noreferrer");
 return renderer.renderToken(tokens,i,opts);
};
for(const kind of ["fence","code_block"]){
 const render=md.renderer.rules[kind];
 md.renderer.rules[kind]=(tokens,i,...args)=>{
 const lang=md.utils.escapeHtml(tokens[i].info.trim().split(/\s/)[0].slice(0,36));
 return '<div class="snippet"><div><span>'+lang+'</span><button type="button">Копировать</button></div>'+render(tokens,i,...args)+'</div>';
 };
}
</script>
<script setup>
import {computed} from "vue";
const props=defineProps({text:String});
const rendered=computed(()=>md.render(props.text||""));
async function copy(event){
 const button=event.target.closest(".snippet button");
 if(!button)return;
 const code=button.closest(".snippet").querySelector("code");
 try{await navigator.clipboard.writeText(code.textContent);button.textContent="Скопировано"}
 catch{const selection=window.getSelection();selection.selectAllChildren(code);button.textContent="Код выделен"}
 setTimeout(()=>button.textContent="Копировать",1800)
}
</script>
<template><div class="markdown" @click="copy" v-html="rendered"></div></template>
<style>
.markdown{overflow-wrap:anywhere;line-height:1.65;margin:10px 0}
.markdown :is(h1,h2,h3,h4,h5,h6){letter-spacing:-.02em;font-weight:650;line-height:1.35;padding:0;margin:1.3em 0 .55em;font-size:17px}
.markdown h1{font-size:23px}.markdown h2{font-size:20px}
.markdown p{white-space:normal;margin:.65em 0}
.markdown :first-child{margin-top:0}
.markdown blockquote{border-left:3px solid #7eae9e;margin:12px 0;padding:1px 16px;color:#475a52}
.markdown :is(ol,ul){padding-left:24px;margin:8px 0}
.markdown li+li{margin-top:4px}
.markdown hr{border:0;border-top:1px solid #d9e3df}
.markdown a{color:#006954;text-underline-offset:3px}
.markdown table{display:block;overflow:auto;border-collapse:collapse;margin:16px 0;font-size:14px}
.markdown :is(td,th){text-align:left;padding:7px 12px;border:1px solid #dce5e1;min-width:94px}
.markdown th{background:#eef4f1}
.markdown code{font: .91em/1.55 ui-monospace,Consolas,monospace;background:#eef2ef;border-radius:3px;padding:2px 4px}
.snippet{margin:14px 0;background:#192522;color:#edf7f2;border-radius:7px;overflow:hidden}
.snippet>div{color:#c6dcd2;background:#273732;display:flex;align-items:center;justify-content:space-between;padding-left:15px;font:12px monospace}
.snippet button{color:inherit;font:13px system-ui}
.snippet button:hover{background:#354b43}
.snippet pre{margin:0;padding:14px;max-height:none;white-space:pre;overflow:auto;font-size:15px}
.snippet code{background:none;padding:0}
</style>
