"""Runs an authenticated, loopback-only SMB service against the compiled VPN test."""
from pathlib import Path
import os, subprocess, tempfile, secrets, sys, threading
from impacket.smbserver import SimpleSMBServer
from impacket.ntlm import compute_lmhash, compute_nthash

def main():
    binary=None
    if len(sys.argv)==3 and sys.argv[1]=="--test-binary":
        binary=str(Path(sys.argv[2]).resolve())
    elif len(sys.argv)>2:
        raise ValueError("expected a Go tool path or --test-binary <path>")
    go_bin=sys.argv[1] if len(sys.argv)==2 else "go"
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
            command=([binary,'-test.run','^TestSMBThroughVPN$','-test.v'] if binary else [go_bin,'test','-count=1','-tags','smblive','-run','^TestSMBThroughVPN$','-v','.'])
            subprocess.run(command,
                           cwd=root/'vpn',env={**os.environ,'CZ_TEST_SMB':f'{host}:{port}','CZ_TEST_PASSWORD':password},check=True)
            if (ro/'should-not-exist.bin').exists():
                raise RuntimeError('The read-only share was modified')
        finally: server.getServer().shutdown();server.stop();ro.chmod(0o755)
if __name__=='__main__': main()
