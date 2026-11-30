"""Build the two Windows x64 role installers from this source."""
from pathlib import Path
import argparse, hashlib, subprocess, os, tempfile, shutil, sys, urllib.request, zipfile, json
import build
from preview_resources import go_resource_object, pe_resources

root=Path(__file__).resolve().parents[1]
vpn=root/'vpn'
payload=vpn/'payload'
parser=argparse.ArgumentParser()
parser.add_argument('--go',default='go')
parser.add_argument('--signed-desktops',type=Path,help='Previously verified SignPath desktop outputs for the roles signing stage')
parser.add_argument('--wintun-zip',type=Path)
parser.add_argument('--output',type=Path,default=root/'out'/'private-6')
args=parser.parse_args()
args.output.mkdir(parents=True,exist_ok=True)
payload.mkdir(exist_ok=True)
go=args.go
expected='07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51'
with tempfile.TemporaryDirectory() as temp:
    t=Path(temp);archive=args.wintun_zip
    if archive is None:
        archive=t/'wintun.zip'
        urllib.request.urlretrieve('https://www.wintun.net/builds/wintun-0.14.1.zip',archive)
    if hashlib.sha256(archive.read_bytes()).hexdigest()!=expected:raise RuntimeError('Unexpected Wintun archive')
    with zipfile.ZipFile(archive) as z:
        (payload/'wintun.dll').write_bytes(z.read('wintun/bin/amd64/wintun.dll'))
        notice=[b'Wintun 0.14.1\n'+z.read('wintun/LICENSE.txt'),b'ChaZeum NAS\n'+(root/'LICENSE').read_bytes()]
    # Include notices for third-party code linked into the shipping Windows binary.
    subprocess.run([go,'mod','download'],cwd=vpn,check=True)
    mod=json.loads(subprocess.check_output([go,'env','-json','GOMODCACHE','GOROOT'],cwd=vpn))
    notice.append(b'Go standard library\n'+(Path(mod['GOROOT'])/'LICENSE').read_bytes())
    for name in ['github.com/ledongthuc/pdf','github.com/richardlehane/mscfb','github.com/richardlehane/msoleps','go.etcd.io/bbolt','golang.org/x/sys','golang.org/x/net','golang.org/x/crypto','golang.zx2c4.com/wireguard','golang.zx2c4.com/wireguard/windows','golang.zx2c4.com/wintun']:
        md=json.loads(subprocess.check_output([go,'list','-m','-json',name],cwd=vpn));folder=Path(md['Dir'])
        legal=next((folder/n for n in ['LICENSE','COPYING','COPYING.LIB','LICENSE.txt'] if (folder/n).exists()),None)
        if legal:notice.extend([f"{name} {md['Version']}\n".encode()+legal.read_bytes()])
        else:raise RuntimeError('Missing license for '+name)
    (payload/'notices.txt').write_bytes(b'\n\n'.join(notice))
    subprocess.run([sys.executable,root/'tools/build.py'],check=True)
    subprocess.run([sys.executable,root/'tests/check.py'],check=True)
    for role in ['Server','Client']:
        r=role.upper() if role=='Server' else 'USER'
        desktop=root/'out'/('Chazeum-NAS_'+r+'.exe')
        embedded=desktop
        if args.signed_desktops:
            sys.path.insert(0,str(root/'release'))
            from verify_payload import match_payload
            embedded=args.signed_desktops / desktop.name
            match_payload(desktop.read_bytes(),embedded.read_bytes())
        shutil.copyfile(embedded,payload/'desktop.exe')
        res=t/role;res.mkdir();build.resource(res,role=='Server')
        syso=vpn/'version_windows_amd64.syso';go_resource_object(res/'resource.obj',syso)
        try:
            out=(args.output/f'Chazeum-NAS_{r}_6.4.0.3.exe').resolve()
            subprocess.run([go,'build','-trimpath','-buildvcs=false','-ldflags',f'-s -w -H=windowsgui -X main.role={role}','-o',out,'.'],cwd=vpn,env={**os.environ,'CGO_ENABLED':'0','GOOS':'windows','GOARCH':'amd64'},check=True)
            b=out.read_bytes()
            assert pe_resources(b)==pe_resources(desktop.read_bytes()),'Windows installer resource mismatch'
            assert embedded.read_bytes() in b and (payload/'wintun.dll').read_bytes() in b
            print(role,len(b),hashlib.sha256(b).hexdigest(),flush=True)
        finally:syso.unlink(missing_ok=True)
