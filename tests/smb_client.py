"""Read/write verification for two controlled SMB test endpoints."""
import hashlib, io, os, secrets, sys
from impacket.smbconnection import SMBConnection, SessionError
from impacket.smb3structs import SMB2_DIALECT_002
action,port=sys.argv[1],int(sys.argv[2])
key=os.environ['CZ_TEST_PASSWORD']
def connect(pw):
    conn=SMBConnection('CZ-TEST','127.0.0.1',sess_port=port,timeout=7,preferredDialect=SMB2_DIALECT_002)
    try: conn.login('cz-test',pw)
    except BaseException:
        conn.close();raise
    return conn
def close(conn):
    try: conn.logoff()
    finally: conn.close()
if action=='badpass':
    try: conn=connect(key+'-wrong')
    except SessionError as err:
        if err.getErrorCode()!=0xC000006D: raise
    else:
        close(conn);raise RuntimeError('invalid password accepted')
else:
    c=connect(key)
    try:
        if action=='write':
            data=secrets.token_bytes(262144)
            c.putFile('DATA','vpn-roundtrip.bin',io.BytesIO(data).read)
            print(hashlib.sha256(data).hexdigest())
        elif action=='read':
            out=io.BytesIO();c.getFile('DATA','vpn-roundtrip.bin',out.write)
            if len(out.getvalue())!=262144:raise RuntimeError('truncated file')
            print(hashlib.sha256(out.getvalue()).hexdigest())
        elif action=='readonly':
            try:c.putFile('READONLY','should-not-exist.bin',io.BytesIO(b'write test').read)
            except SessionError as e:
                if e.getErrorCode() not in (0xC0000022,0xC00000A2):raise
            else:raise RuntimeError('read-only file created')
    finally:close(c)
