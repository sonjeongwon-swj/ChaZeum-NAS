"""Runs an authenticated, loopback-only SMB service against the compiled VPN test."""
from pathlib import Path
import os, subprocess, tempfile, secrets, sys, threading
from impacket.smbserver import SimpleSMBServer
from impacket.ntlm import compute_lmhash, compute_nthash

def main():
    go_bin=sys.argv[1] if len(sys.argv)>1 else "go"
    root=Path(__file__).resolve().parents[1]
    with tempfile.TemporaryDirectory() as td:
        data=Path(td)/'data';data.mkdir()
        ro=Path(td)/'readonly';ro.mkdir();ro.chmod(0o555)
        password=secrets.token_hex(18)
        server=SimpleSMBServer(listenAddress='127.0.0.1',listenPort=0)
        server.setSMB2Support(True)
        server.addCredential('cz-test',0,compute_lmhash(password),compute_nthash(password))
        server.addShare('DATA',str(data))
        server.addShare('READONLY',str(ro),readOnly='yes')
        server.setLogFile(str(Path(td)/'smb.log'))
        thread=threading.Thread(target=server.start,daemon=True);thread.start()
        host,port=server.getServer().server_address
        try:
            subprocess.run([go_bin,'test','-count=1','-tags','smblive','-run','^TestSMBThroughVPN$','-v','.'],
                           cwd=root/'vpn',env={**os.environ,'CZ_TEST_SMB':f'{host}:{port}','CZ_TEST_PASSWORD':password},check=True)
            if (ro/'should-not-exist.bin').exists():
                raise RuntimeError('The read-only share was modified')
        finally: server.getServer().shutdown();server.stop();ro.chmod(0o755)
if __name__=='__main__': main()
