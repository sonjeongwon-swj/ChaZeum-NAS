import datetime
from contextlib import closing
import email
from email import policy
import ipaddress
from pathlib import Path
import smtplib
import socket
import ssl
import tempfile
import threading
import unittest
from unittest.mock import patch

from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import NameOID
import supporter_mail as m


class MailTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.db = m.database(Path(self.tmp.name) / "donations.db")
        self.addCleanup(self.db.close)
        self.key = m.Ed25519PrivateKey.from_private_bytes(bytes(range(32)))
        self.donor = "Donor+nas@EXAMPLE.org"
        self.mail = dict(sender="nas@example.org", host="127.0.0.1", port=465, security="TLS",
                         user="nas", password="fixture-only")

    def confirm(self, amount=10000, confirmed=True):
        m.confirm_deposit(self.db, self.key, "fixture-1", self.donor, amount, confirmed)

    def test_threshold_duplicate_and_registration_vector(self):
        for amount, checked in [(9999, True), (10000, False)]:
            with self.assertRaises(ValueError):
                self.confirm(amount, checked)
        self.assertEqual(self.db.execute("SELECT count(*) FROM donations").fetchone()[0], 0)
        self.confirm()
        self.confirm()
        row = self.db.execute("SELECT * FROM donations").fetchone()
        self.assertEqual(row["serial"], "CZ1-lln1AjMsFEhSJzZ_I__1BNVAYmkpwdcOG9BZDDDDVAHZzbkyUQL16tBLK5wrAq8464BbE6MsMlgGwpwniWI8Cg")
        self.assertEqual(m.public_key(self.key), "A6EHv_POEL4dcN0Y50vAmWfk1jCbpQ1fHdyGZBJVMbg")
        with self.assertRaises(ValueError):
            self.confirm(12000)
        with self.assertRaises(ValueError):
            m.confirm_deposit(self.db, self.key, "fixture-1","another@example.org",10000, True)
        with self.assertRaises(ValueError):
            m.normalize_email("a@example.org\r\nBcc: b@example.org")
        m.confirm_deposit(self.db, self.key, "fixture-2", self.donor, 15000, True)

    def test_failure_retry_and_uncertain_delivery(self):
        self.confirm()
        ids = []
        def flaky(msg, unused):
            ids.append(msg["Message-ID"])
            if len(ids) == 1: raise smtplib.SMTPAuthenticationError(535,b"test rejection")
            if len(ids) == 2: raise m.DeliveryUnknown()
        with self.assertRaises(smtplib.SMTPAuthenticationError): m.deliver(self.db,"fixture-1",self.mail,flaky)
        with self.assertRaises(m.DeliveryUnknown): m.deliver(self.db,"fixture-1",self.mail,flaky)
        with self.assertRaises(ValueError): m.deliver(self.db,"fixture-1",self.mail,flaky)
        m.deliver(self.db,"fixture-1",self.mail,flaky,retry_reviewed=True)
        m.deliver(self.db,"fixture-1",self.mail,flaky)
        self.assertEqual(len(ids),3)
        self.assertEqual(len(set(ids)),1)
        self.assertEqual(self.db.execute("SELECT state FROM donations").fetchone()[0],"sent")

    def test_issue_then_manually_send_without_smtp(self):
        req = dict(action="prepare", receipt="bank-4", won=10000, email=self.donor, confirmed=True)
        first = m.console_request(self.db,self.key,req)
        self.assertIn(m.make_serial(self.key,self.donor),first["body"])
        self.assertEqual(first["body"],m.console_request(self.db,self.key,req)["body"])
        with self.assertRaises(ValueError):
            m.console_request(self.db,self.key,dict(req,action="mark-sent",email="other@example.org"))
        m.console_request(self.db,self.key,dict(req,action="mark-sent"))
        self.assertEqual(m.console_request(self.db,self.key,{"action":"load"})["pending"],[])
        with self.assertRaises(ValueError): m.console_request(self.db,self.key,req)

    def test_real_tls_smtp_and_email_contents(self):
        # Only loopback is bound. A private CA is trusted only in this test.
        folder = Path(self.tmp.name)
        key = ec.generate_private_key(ec.SECP256R1())
        name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME,"localhost")])
        now = datetime.datetime.now(datetime.timezone.utc)
        cert = (x509.CertificateBuilder().subject_name(name).issuer_name(name).public_key(key.public_key())
                .serial_number(1).not_valid_before(now-datetime.timedelta(days=1)).not_valid_after(now+datetime.timedelta(days=1))
                .add_extension(x509.SubjectAlternativeName([x509.IPAddress(ipaddress.ip_address("127.0.0.1"))]),False)
                .sign(key,hashes.SHA256()))
        (folder/"tls.pem").write_bytes(cert.public_bytes(serialization.Encoding.PEM))
        (folder/"key.pem").write_bytes(key.private_bytes(serialization.Encoding.PEM,serialization.PrivateFormat.PKCS8,serialization.NoEncryption()))
        client = ssl.create_default_context(cafile=str(folder/"tls.pem"))
        server = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        server.load_cert_chain(folder/"tls.pem",folder/"key.pem")
        self.confirm()
        for mode in ("TLS","STARTTLS"):
            payload = []
            errors = []
            with closing(socket.socket()) as listener:
                listener.bind(("127.0.0.1",0))
                listener.listen(1)
                listener.settimeout(6)
                def receive():
                    try:
                        conn,_ = listener.accept()
                        conn.settimeout(6)
                        if mode == "TLS": conn=server.wrap_socket(conn,server_side=True)
                        stream=conn.makefile("rwb", buffering=0)
                        try:
                            stream.write(b"220 loopback\r\n")
                            while line:=stream.readline():
                                cmd=line.split()[0].upper()
                                if cmd==b"EHLO":
                                    stream.write(b"250-loopback\r\n250-STARTTLS\r\n250 AUTH PLAIN\r\n")
                                elif cmd==b"STARTTLS":
                                    stream.write(b"220 ready\r\n")
                                    stream.close()
                                    conn=server.wrap_socket(conn,server_side=True)
                                    stream=conn.makefile("rwb",buffering=0)
                                elif cmd==b"AUTH":
                                    if not isinstance(conn,ssl.SSLSocket): raise AssertionError("unencrypted authentication")
                                    stream.write(b"235 OK\r\n")
                                elif cmd in (b"MAIL",b"RCPT"): stream.write(b"250 OK\r\n")
                                elif cmd==b"DATA":
                                    stream.write(b"354 send message\r\n")
                                    while (line:=stream.readline()) not in (b".\r\n",b""): payload.append(line)
                                    stream.write(b"250 accepted\r\n")
                                    return
                                else: raise AssertionError(cmd)
                        finally:
                            stream.close()
                            conn.close()
                    except Exception as err: errors.append(err)
                worker=threading.Thread(target=receive,daemon=True)
                worker.start()
                self.mail.update(port=listener.getsockname()[1],security=mode)
                with patch.object(ssl,"create_default_context",return_value=client):
                    m.deliver(self.db,"fixture-1",self.mail,retry_reviewed=(mode=="STARTTLS"))
                worker.join(8)
                self.assertFalse(worker.is_alive())
                self.assertEqual(errors,[])
            msg=email.message_from_bytes(b"".join(payload),policy=policy.default)
            self.assertEqual(str(msg["To"]),"Donor+nas@example.org")
            self.assertIn(m.make_serial(self.key,self.donor),msg.get_content())
            self.assertIn("모든 기능은 무료",msg.get_content())


if __name__=="__main__": unittest.main()
