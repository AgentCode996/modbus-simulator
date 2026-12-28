"""Independent end-to-end server client, including a Linux virtual serial pair."""
import os,pty,select,subprocess,sys,time,urllib.request,json,struct,socket,termios,tty
exe=sys.argv[1] if len(sys.argv)>1 else "../dist/ModbusSimulator-linux-amd64"
p=subprocess.Popen([exe,"-headless"],stdout=subprocess.PIPE,text=True)
url=p.stdout.readline().strip()
base,token=url.split("#")
def api(ep,body=None):
 req=urllib.request.Request(base+"api/"+ep, data=json.dumps(body).encode() if body is not None else None,headers={"X-Local-Token":token,"Content-Type":"application/json"})
 with urllib.request.urlopen(req,timeout=5) as r:return json.load(r)
def crc(b):
 c=65535
 for v in b:
  c^=v
  for i in range(8): c=(c>>1)^0xa001 if c&1 else c>>1
 return c
def frame(mode,pdu,tx=123,uid=1):
 d=bytes([uid])+pdu
 if mode=="TCP":return struct.pack(">HHH",tx,0,len(d))+d
 if mode=="RTU":return d+struct.pack("<H",crc(d))
 return b":"+ (d+bytes([-sum(d)&255])).hex().upper().encode()+b"\r\n"
def config(mode,link,**kw):
 return dict(protocol=mode,link=link,host="127.0.0.1",port=0,serial="",baud=19200,dataBits=8,parity="None",stopBits=1,units=[1,2],**kw)
def test(mode,link):
 c=config(mode,link)
 master=slave=None
 if link=="Serial":
  master,slave=pty.openpty();tty.setraw(slave);c["serial"]=os.ttyname(slave)
 api("start",c);state=api("status");assert state["running"],state
 if link!="Serial":
  host,port=state["endpoint"].split(":");s=socket.socket(socket.AF_INET,socket.SOCK_STREAM if link=="TCP" else socket.SOCK_DGRAM);s.settimeout(3);s.connect((host,int(port)))
 def exchange(req,res,tx):
  a=frame(mode,req,tx);want=frame(mode,res,tx)
  if link=="Serial":
   os.write(master,a[:2]);time.sleep(.004);os.write(master,a[2:]);out=b"";deadline=time.monotonic()+3
   while len(out)<len(want):
    remaining=deadline-time.monotonic();assert remaining>0,(a.hex(),out.hex(),want.hex())
    if select.select([master],[],[],remaining)[0]:out+=os.read(master,1024)
  else:
   s.sendall(a);out=s.recv(1024)
   while link=="TCP" and len(out)<len(want):out+=s.recv(1024)
  assert out==want,(mode,link,a.hex(),out.hex(),want.hex())
 try:
  exchange(bytes.fromhex("06ffffcafe"),bytes.fromhex("06ffffcafe"),1)
  exchange(bytes.fromhex("03ffff0001"),bytes.fromhex("0302cafe"),2)
  exchange(bytes.fromhex("03ffff0002"),bytes.fromhex("8302"),3)
  print(mode,link,"actual read/write/range exception passed")
 finally:
  api("stop",{})
  if master is not None:os.close(master);os.close(slave)
  else:s.close()
try:
 for mode in ("TCP","RTU","ASCII"):
  for link in ("TCP","UDP","Serial"):test(mode,link)
 # authenticated local UI API and unauthorized protection
 try:urllib.request.urlopen(base+"api/status");raise AssertionError("unauthorized accepted")
 except urllib.error.HTTPError as e:assert e.code==403
 for order,expected in {"ABCD":[0x1122,0x3344],"BADC":[0x2211,0x4433],"CDAB":[0x3344,0x1122],"DCBA":[0x4433,0x2211]}.items():
  q=dict(unit=1,area="holding",address=65534,type="uint32",order=order,length=2,value="287454020");r=api("write",q);assert r["raw"]==expected and r["value"]==q["value"],r
 snap=api("export");api("import",snap);assert api("read",q)["raw"]==expected
 q=dict(unit=1,area="holding",address=42,type="uint16",order="ABCD",length=1,value="17")
 api("timer/start",{"request":q,"interval":100})
 api("write",dict(q,value="23"));time.sleep(.25)
 assert api("read",q)["value"]=="17"
 api("timer/stop",{});api("write",dict(q,value="23"));time.sleep(.2)
 assert api("read",q)["value"]=="23"
 print("UI API authentication, write/read, backup/restore and background timer passed")
finally:
 try:api("exit",{})
 except Exception:pass
 p.wait(timeout=10)
