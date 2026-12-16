import base64,json,hmac,struct
import tempfile,subprocess as sp,os,time,pathlib
from playwright.sync_api import sync_playwright
with tempfile.TemporaryDirectory() as td:
 d=pathlib.Path(td)
 exe=os.path.abspath('duo2')
 sp.run([exe,'init'],cwd=d,input=b'demo-password-for-test\n',check=True,stdout=sp.DEVNULL)
 secret=base64.b64decode(json.loads((d/'access.json').read_text())['Key'])
 def pin():
  h=hmac.digest(secret,struct.pack('>Q',int(time.time()/30)),'sha1')
  i=h[-1]&15
  return "%06d"%((int.from_bytes(h[i:i+4],'big')&0x7fffffff)%1000000)

 sp.run(['/usr/bin/git','init','-q',str(d/'work')],check=True)
 for cmd,body in [('claude','''if [ "$1" = auth ];then
 if [ "$2" = login ];then echo "https://claude.ai/oauth/authorize?client_id=test";read code;exit 0;fi
 echo '{"loggedIn":true}';exit 0
fi
echo "$@" >> ../calls
p=$(cat)
case "$p" in *SLEEP*) sleep 90;; esac
echo '{"type":"stream_event","event":{"delta":{"text":"draft"}}}'
echo '{"type":"result","usage":{"input_tokens":8,"output_tokens":1},"result":"План готов"}'
'''),('codex','''echo "$@" >> ../calls
p=$(cat)
echo '{"type":"item.completed","item":{"type":"agent_message","text":"APPROVED"}}'
echo '{"type":"turn.completed","usage":{"input_tokens":18,"output_tokens":3}}'
''')]:
  body=body.replace("План готов","План готов "+"Подробный пример "*250)
  f=d/cmd;f.write_text('#!/bin/sh\n'+body);f.chmod(0o700)
 env={**os.environ,'DUO_LISTEN_HOST':'127.0.0.1','DUO_TEST_PREFIX':td,'PROJECTS':'sandbox','DOMAIN':'localhost:18443','HOME':td,'PATH':td+':/usr/bin:/bin'}
 procs=[]
 for role in ['Claude','Codex','Git']:
  (d/'ipc'/('sandbox-'+role.lower())).mkdir(parents=True)
  procs.append(sp.Popen([exe,'worker'],cwd=d,env={**env,'ROLE':role}))
 procs.append(sp.Popen([exe],cwd=d,env=env))
 try:
  with sync_playwright() as p:
   b=p.chromium.launch(executable_path=os.getenv('CHROMIUM','/tmp/chromium'),args=['--no-sandbox'])
   page=b.new_page(ignore_https_errors=True,viewport={'width':390,'height':844},http_credentials={'username':'duo','password':'demo-password-for-test'})
   page.set_default_timeout(10000); page.on('pageerror',lambda x: print(x))
   page.goto('https://localhost:18443',wait_until='domcontentloaded')
   page.locator('.entry input[type=password]').fill('demo-password-for-test')
   page.locator('.entry input[inputmode=numeric]').fill(pin())
   page.get_by_text('Войти →').click()
   page.locator('.mobile').click()
   page.get_by_text('Агенты и Git').click()
   page.get_by_text('Подключён',exact=True).wait_for()
   page.locator('.account').get_by_text('Git',exact=True).click()
   page.locator('.account').get_by_text('origin:',exact=False).wait_for()
   page.locator('.account header button').click()
   page.locator('.veil').click(position={'x':360,'y':100})
   page.locator('.row select').select_option('auto')
   def submit(x):
    page.locator('textarea').fill(x);page.locator('main .send').click()
   page.locator('.models').click()
   page.locator('[list=claudes]').fill('sonnet')
   page.locator('[list=codexes]').fill('test123')
   page.get_by_text('Сохранить').click()
   page.context.grant_permissions(['clipboard-read','clipboard-write'])
   submit("## Заголовок\n\n**текст**\n\n|A|B|\n|---|---|\n|1|2|\n\n```go\nfmt.Println(1)\n```\n<img src=x onerror=alert()>")
   page.get_by_text('✓ Codex одобрил изменения').wait_for()
   assert page.evaluate('document.body.scrollWidth')<=390
   page.locator('.usage').click()
   page.get_by_text('30 токенов').wait_for()
   page.locator('dialog[open] button').first.click()
   assert page.locator('.markdown table').count()==1
   assert page.locator('.markdown img').count()==0
   page.locator('.snippet button').click()
   page.get_by_text("Скопировано").wait_for()
   assert page.evaluate("navigator.clipboard.readText()").strip()=="fmt.Println(1)"
   submit("Второй раунд")
   page.locator('article').nth(1).get_by_text('✓ Codex одобрил изменения').wait_for()
   for width in [390,1440]:
    page.set_viewport_size({"width":width,"height":820})
    page.locator('.jumpbar button').last.click()
    page.locator('[aria-label="Предыдущая пара"]').click()
    page.locator('.jumpbar .review').click()
    page.wait_for_timeout(150)
    assert page.locator('#msg-1-2').evaluate('(e)=>Math.abs(e.getBoundingClientRect().top-e.closest("section").getBoundingClientRect().top)<3')
    page.locator('.jumpbar .answer').click()
    page.wait_for_timeout(150)
    assert page.locator('#msg-1-1').evaluate('(e)=>Math.abs(e.getBoundingClientRect().top-e.closest("section").getBoundingClientRect().top)<3')
    page.locator('[aria-label="Следующая пара"]').click()
    assert page.evaluate('document.body.scrollWidth')<=width
   submit('SLEEP')
   page.get_by_text('Claude · работает…').wait_for()
   page.get_by_text('■ Стоп').click()
   page.get_by_text('Продолжить').wait_for()
   page.reload(wait_until='domcontentloaded');page.get_by_text('Продолжить').wait_for()
   print((d/'calls').read_text());print('Mobile browser OK')
   b.close()
 finally:
  for proc in procs:proc.terminate()
  for proc in procs:proc.wait()
