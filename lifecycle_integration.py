"""Real Chromium page-close, refresh, multiple tabs, and transport release."""
import json, os, socket, subprocess, sys, time, urllib.request
if os.name != "nt":
    import pty, tty
from playwright.sync_api import sync_playwright

exe = sys.argv[1]
def run(browser, link):
    proc = subprocess.Popen([exe, "-headless", "-exit-with-page"], stdout=subprocess.PIPE, text=True)
    url = proc.stdout.readline().strip()
    base, token = url.split("#")
    context = browser.new_context()
    peer = client = master = slave = None
    def api(ep, body=None):
        req = urllib.request.Request(base+"api/"+ep, data=json.dumps(body).encode() if body is not None else None,
            headers={"X-Local-Token":token,"Content-Type":"application/json"})
        with urllib.request.urlopen(req, timeout=5) as r: return json.load(r)
    def open_page():
        page = context.new_page()
        with page.expect_response(lambda r: r.url.endswith("/api/page") and r.ok):
            page.goto(url, wait_until="domcontentloaded")
        page.wait_for_function("document.getElementById('appVersion').textContent==='1.0.3'")
        return page
    try:
        page = open_page()
        cfg = dict(protocol="RTU" if link=="Serial" else "TCP",link=link,host="127.0.0.1",port=0,serial="",baud=19200,dataBits=8,parity="None",stopBits=1,units=[1])
        if link == "Serial":
            master,slave=pty.openpty();tty.setraw(slave);cfg["serial"]=os.ttyname(slave)
        api("start",cfg)
        state=api("status"); assert state["running"]
        if link != "Serial":
            host,port=state["endpoint"].split(":"); peer=host,int(port)
            if link == "TCP":
                client=socket.create_connection(peer,timeout=2)
        if link == "TCP":
            with page.expect_response(lambda r:r.url.endswith("/api/page") and r.ok): page.reload(wait_until="domcontentloaded")
            time.sleep(6); assert proc.poll() is None and api("status")["running"]
            print("REFRESH PASS",flush=True)
            second=open_page(); page.close()
            time.sleep(6); assert proc.poll() is None and api("status")["running"]
            print("MULTIPLE TABS PASS",flush=True)
            second.close()
        else:
            page.close()
        start=time.monotonic()
        proc.wait(timeout=12)
        assert proc.returncode==0
        if client is not None:
            assert client.recv(1)==b""
        if peer is not None:
            kind=socket.SOCK_STREAM if link=="TCP" else socket.SOCK_DGRAM
            with socket.socket(socket.AF_INET,kind) as s:
                s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
                s.bind(peer)
        else:
            # Linux PTY remains available to reopen after app releases its handle.
            fd=os.open(cfg["serial"],os.O_RDWR|os.O_NOCTTY);os.close(fd)
        try:
            api("status"); raise AssertionError("management listener remains open")
        except urllib.error.URLError: pass
        print(link,"PAGE CLOSED; PROCESS EXITED; TRANSPORT RELEASED",round(time.monotonic()-start,2),"s",flush=True)
    finally:
        context.close()
        if proc.poll() is None: proc.kill();proc.wait(timeout=5)
        if client is not None: client.close()
        if master is not None: os.close(master);os.close(slave)

with sync_playwright() as pw:
    browser=pw.chromium.launch(executable_path=os.environ.get("MODBUS_CHROMIUM"),headless=True)
    for link in (("TCP","UDP") if os.name=="nt" else ("TCP","UDP","Serial")): run(browser,link)
    browser.close()
