import json,os,re,pathlib
D=pathlib.Path(os.environ.get('DUO_DIR','/var/lib/duo2'))
domain=os.environ['DOMAIN']
email=os.environ['EMAIL']
projects=os.environ['PROJECTS'].split(',')
tests=[t for t in os.getenv('DUO_GO_TESTS','').split(',') if t]
assert re.fullmatch('[a-z0-9][a-z0-9.-]+[.][a-z]{2,}',domain) and '..' not in domain
assert re.fullmatch(r'[a-zA-Z0-9+_.-]+@[a-zA-Z0-9.-]+',email)
assert all(re.fullmatch('[a-z0-9][a-z0-9-]{0,30}',p) for p in projects)
assert len(set(projects))==len(projects)
assert set(tests)<=set(projects),'DUO_GO_TESTS: проекта нет в PROJECTS'
services={}
def add(name,image,mem,vols,env,net=None,target=None):
 s=dict(image=image,user='10001:10001',init=True,read_only=True,cap_drop=['ALL'],security_opt=['no-new-privileges:true'],restart='unless-stopped',mem_limit=str(mem)+'m',pids_limit=128,tmpfs=['/tmp:size=128m,mode=1777'],volumes=vols,environment=env,logging={'driver':'json-file','options':{'max-size':'2m','max-file':'2'}})
 if net:s['networks']=net
 else:s['network_mode']='none'
 if target:s['build']={'context':'.','target':target}
 services[name]=s
 return s
nets={'back':{'internal':True},'web':{},'acme':{}}
ng=add('nginx','nginx:stable-alpine',48,[f'{D}/tls:/tls:ro',f'{D}/challenge:/challenge:ro','./deploy/nginx.sh:/run/nginx.sh:ro'],{'DOMAIN':domain},['back','web'])
ng.update(ports=['80:8080','443:8443'],entrypoint=['/bin/sh','/run/nginx.sh'])
cert=add('certbot','certbot/certbot:latest',160,[f'{D}/tls:/tls',f'{D}/challenge:/challenge',f'{D}/acme:/etc/letsencrypt','./deploy/cert.sh:/run/cert.sh:ro'],{'DOMAIN':domain,'EMAIL':email,'HOME':'/tmp'},['acme'])
cert['entrypoint']=['/bin/sh','/run/cert.sh']
vol=[f'{D}/data:/data']
server=add('server','duo-local:server',180,vol,{'DOMAIN':domain,'PROJECTS':','.join(projects),'DUO_GO_TESTS':','.join(tests),'TRUST_NGINX':'1','GOMEMLIMIT':'100MiB'},['back'],'base')
server['working_dir']='/data'
for p in projects:
 root=D/'projects'/p
 for role,mem,target in [('Claude',850,'cli'),('Codex',650,'cli'),('Git',112,'git'),('Test',650,'test')]:
  if role=='Test' and p not in tests:continue
  key=p+'-'+role.lower()
  sock=root/(role.lower()+'-ipc')
  vol.append(f'{sock}:/ipc/{key}:ro')
  work=root/'work'
  mounts=[f'{sock}:/run/duo',f'{work}:/work'+(':ro' if role in ('Codex','Test') else '')]
  if role=='Claude':mounts.append(f'{work}/.git:/work/.git:ro')
  if role!='Test':mounts.append(f'{root}/{role.lower()}:/home/duo')
  network=None
  if role!='Test':
   nets[key]={}
   network=[key]
  add(key,'duo-local:'+target,mem,mounts,{'ROLE':role},network,target if not any(s.get('build',{}).get('target')==target for s in services.values()) else None)
print(json.dumps({'name':'duo2','services':services,'networks':nets},indent=2))
