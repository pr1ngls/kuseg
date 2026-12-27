"""Issue mesh requests on the isolated kuseg-flat kind namespace."""
import argparse
import json
import time
from urllib.request import urlopen

p=argparse.ArgumentParser()
p.add_argument('--context',required=True)
p.add_argument('--interval',type=int,default=5)
p.add_argument('--namespace',default='kuseg-flat')
a=p.parse_args()
if not a.context.startswith('kind-') or a.interval<3: p.error('Use a kind context and interval >= 3')
while True:
 try:
  # The buyer deliberately fans out to every service. Other workloads also
  # poll peers, making the unsegmented east-west surface observable.
  for name in ('frontend','api','backend','database','cache','worker'):
   with urlopen(f'http://{name}.{a.namespace}.svc:8080/work',timeout=3) as r: json.load(r)
  print('six workloads responded',flush=True)
 except Exception as e: print('mesh sample failed:',type(e).__name__,flush=True)
 time.sleep(a.interval)
