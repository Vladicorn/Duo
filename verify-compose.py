import json,sys
services=json.load(sys.stdin)['services']
for name,s in services.items():
 assert s['read_only'] and s['user']=='10001:10001'
 assert 'ALL' in s['cap_drop'] and 'no-new-privileges:true' in s['security_opt']
 assert (not s.get('ports')) == (name!='nginx')
 v={x['target']:x for x in s['volumes']}
 assert not any(x['source']=='/' or 'docker.sock' in x['source'] for x in v.values())
 if name.endswith(('-claude','-codex','-git','-test')):
  p,role=name.rsplit('-',1)
  assert all('/projects/'+p+'/' in x['source'] for x in v.values())
  assert bool(v['/work'].get('read_only'))==(role in ['codex','test'])
  if role=='claude':assert v['/work/.git']['read_only']
  if role!='test':assert v['/home/duo']['source'].endswith('/'+role)
  assert '/data' not in v
print('Compose policy OK')
