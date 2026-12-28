"""End-to-end streaming connection lifecycle; works without an installed browser."""
import http.client, json, os, socket, subprocess, sys, time, urllib.request
from urllib.parse import urlparse
if os.name!="nt":
    import pty,tty
exe=sys.argv[1]
for link in (("TCP","UDP") if os.name=="nt" else ("TCP","UDP","Serial")):
    proc=subprocess.Popen([exe,"-headless","-exit-with-page"],stdout=subprocess.PIPE,text=True)
    url=proc.stdout.readline().strip()
    base,token=url.split("#"); hp=urlparse(base)
    master=slave=client=None
    streams=[]
    def api(ep,body=None):
        req=urllib.request.Request(base+"api/"+ep,data=json.dumps(body).encode() if body is not None else None,
            headers={"X-Local-Token":token,"Content-Type":"application/json"})
        with urllib.request.urlopen(req,timeout=5) as r:return json.load(r)
    def connect():
        c=http.client.HTTPConnection(hp.hostname,hp.port,timeout=5)
        c.request("GET","/api/page",headers={"X-Local-Token":token})
        r=c.getresponse();assert r.status==200 and r.readline()==b"alive\n"
        streams.append((c,r))
        return c,r
    def close(pair):
        c,r=pair
        if c.sock:
            c.sock.shutdown(socket.SHUT_RDWR)
        r.close();c.close()
    try:
        a=connect()
        cfg=dict(protocol="RTU" if link=="Serial" else "TCP",link=link,host="127.0.0.1",port=0,serial="",baud=19200,dataBits=8,parity="None",stopBits=1,units=[1])
        if link=="Serial":
            master,slave=pty.openpty();tty.setraw(slave);cfg["serial"]=os.ttyname(slave)
        api("start",cfg);state=api("status");assert state["running"]
        peer=None
        if link!="Serial":
            host,port=state["endpoint"].split(":");peer=host,int(port)
            if link=="TCP":client=socket.create_connection(peer,timeout=2)
        q=dict(unit=1,area="holding",address=42,type="uint16",order="ABCD",length=1,value="17")
        api("timer/start",{"request":q,"interval":100})
        if link=="TCP":
            close(a);time.sleep(1);a=connect()
            time.sleep(6);assert proc.poll() is None and api("status")["running"]
            b=connect();close(a)
            time.sleep(6);assert proc.poll() is None and api("status")["running"]
            print("REFRESH AND MULTIPLE CONNECTIONS PASS",flush=True)
            close(b)
        else: close(a)
        start=time.monotonic();proc.wait(timeout=12);assert proc.returncode==0
        if client is not None:assert client.recv(1)==b""
        if peer:
            kind=socket.SOCK_STREAM if link=="TCP" else socket.SOCK_DGRAM
            with socket.socket(socket.AF_INET,kind) as s:
                s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1);s.bind(peer)
        else:
            fd=os.open(cfg["serial"],os.O_RDWR|os.O_NOCTTY);os.close(fd)
        try:api("status");raise AssertionError("management port still alive")
        except urllib.error.URLError:pass
        print(link,"LAST CONNECTION CLOSED; ALL RELEASED",round(time.monotonic()-start,2),"s",flush=True)
    finally:
        for c,r in streams:
            r.close();c.close()
        if proc.poll() is None:proc.kill();proc.wait(timeout=5)
        if client is not None:client.close()
        if master is not None:os.close(master);os.close(slave)
