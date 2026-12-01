"""Private operator console for bank-confirmed ChaZeum NAS supporter mail."""
import argparse
import base64
from contextlib import closing
import ctypes
from ctypes import wintypes
from datetime import datetime, timezone
from email.message import EmailMessage
import hashlib
import json
import os
from pathlib import Path
import re
import smtplib
import sqlite3
import ssl
import subprocess
import sys
import tempfile
import time
import uuid

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives.serialization import Encoding, NoEncryption, PrivateFormat, PublicFormat


def normalize_email(value):
    value = value.strip(" ")
    local, at, domain = value.partition("@")
    parts = domain.lower().split(".")
    atom = r"[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+"
    if (not at or not value.isascii() or len(value) > 254 or len(local) > 64
            or not re.fullmatch(atom + r"(?:\." + atom + ")*", local) or len(parts) < 2
            or any(not re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", p) for p in parts)):
        raise ValueError("이메일 주소를 확인하세요.")
    return local + "@" + ".".join(parts)


def encoded(raw):
    return base64.urlsafe_b64encode(raw).decode("ascii").rstrip("=")


def public_key(key):
    return encoded(key.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw))


def make_serial(key, email):
    digest = hashlib.sha256(normalize_email(email).encode("ascii")).hexdigest()
    return "CZ1-" + encoded(key.sign(("ChaZeumNAS/supporter/v1\n" + digest).encode("ascii")))


def user_protect(raw, encrypt):
    class Blob(ctypes.Structure):
        _fields_ = [("size", wintypes.DWORD), ("data", ctypes.c_void_p)]
    buffer = ctypes.create_string_buffer(raw)
    source = Blob(len(raw), ctypes.addressof(buffer))
    dest = Blob()
    crypt = ctypes.WinDLL("crypt32", use_last_error=True)
    fx = crypt.CryptProtectData if encrypt else crypt.CryptUnprotectData
    # CRYPTPROTECT_UI_FORBIDDEN, default current-user scope
    ok = fx(ctypes.byref(source), None, None, None, None, 1, ctypes.byref(dest))
    if not ok:
        raise ctypes.WinError(ctypes.get_last_error())
    try:
        return ctypes.string_at(dest.data, dest.size)
    finally:
        ctypes.windll.kernel32.LocalFree(ctypes.c_void_p(dest.data))


def key_for_operator(directory, published, initialize=False):
    file = directory / "supporter.dpapi"
    if initialize and not file.exists():
        if published.exists():
            raise ValueError("기존 공개키에 대응하는 운영자 키의 복원이 필요합니다.")
        key = Ed25519PrivateKey.generate()
        secret = key.private_bytes(Encoding.Raw, PrivateFormat.Raw, NoEncryption())
        protected = user_protect(secret, True)
        with tempfile.NamedTemporaryFile(dir=directory, delete=False) as temp:
            temp.write(protected)
        try:
            os.link(temp.name, file)
        finally:
            Path(temp.name).unlink()
    if not file.is_file():
        raise ValueError("키를 만든 Windows 운영자 계정에서 실행하세요.")
    key = Ed25519PrivateKey.from_private_bytes(user_protect(file.read_bytes(), False))
    if initialize and not published.exists():
        with published.open("x", encoding="ascii", newline="\n") as public:
            public.write(public_key(key) + "\n")
    if published.read_text(encoding="ascii").strip() != public_key(key):
        raise ValueError("이 버전의 공개키와 운영자 키가 일치하지 않습니다.")
    return key


def database(path):
    con = sqlite3.connect(path, timeout=12)
    con.row_factory = sqlite3.Row
    con.execute("""CREATE TABLE IF NOT EXISTS donations (
        receipt TEXT PRIMARY KEY, email TEXT NOT NULL, won INTEGER NOT NULL,
        serial TEXT NOT NULL, mail_id TEXT NOT NULL UNIQUE, state TEXT NOT NULL,
        updated INTEGER NOT NULL, attempt TEXT NOT NULL DEFAULT '')""")
    con.execute("CREATE TABLE IF NOT EXISTS settings (name TEXT PRIMARY KEY, value TEXT NOT NULL)")
    return con


def confirm_deposit(con, key, receipt, email, won, confirmed):
    receipt = receipt.strip()
    if not confirmed or type(won) is not int or won < 10_000 or won > 2**63-1:
        raise ValueError("실제 입금 내역에서 1만 원 이상을 확인한 후 발급하세요.")
    if not receipt or len(receipt) > 120 or not receipt.isprintable():
        raise ValueError("계좌 거래 내역의 고유 거래번호를 입력하세요.")
    email = normalize_email(email)
    with con:
        con.execute("BEGIN IMMEDIATE")
        existing = con.execute("SELECT email, won FROM donations WHERE receipt=?", (receipt,)).fetchone()
        if existing:
            if existing["email"] != email or existing["won"] != won:
                raise ValueError("같은 거래번호로 다른 이메일이나 금액이 이미 기록돼 있습니다.")
            return
        con.execute("INSERT INTO donations(receipt,email,won,serial,mail_id,state,updated) VALUES(?,?,?,?,?,'pending',?)",
                    (receipt, email, won, make_serial(key, email), uuid.uuid4().hex, int(time.time())))


class DeliveryUnknown(Exception):
    """The SMTP server may already have accepted this message."""


def mail_body(row):
    return ("차즘 NAS를 응원해 주셔서 고맙습니다. 계좌 후원 입금을 확인했습니다.\n\n"
            + "등록 이메일  " + row["email"] + "\n후원자 시리얼\n" + row["serial"]
            + "\n\n서버용 또는 사용자용 차즘 NAS에서 ‘이용 상태 · 후원 등록’을 열고 "
            + "위 이메일과 시리얼을 입력하세요. 30일 체험 후에도 모든 기능은 무료입니다.\n\n"
            + "발급 확인번호  CZM-" + row["mail_id"] + "\n")


def smtp_session(options):
    context = ssl.create_default_context()
    host, port, security, user, password = (options[k] for k in ("host", "port", "security", "user", "password"))
    if not host or not user or not password or not 0 < int(port) < 65536 or security not in ("TLS", "STARTTLS"):
        raise ValueError("발송 서버, 포트, 보안 방식, 계정과 앱 비밀번호를 확인하세요.")
    if security == "TLS":
        smtp = smtplib.SMTP_SSL(host, int(port), timeout=25, context=context)
    else:
        smtp = smtplib.SMTP(host, int(port), timeout=25)
    try:
        if security == "STARTTLS":
            smtp.starttls(context=context)
        smtp.login(user, password)
        return smtp
    except BaseException:
        smtp.close()
        raise


def send_smtp(message, options):
    smtp = smtp_session(options)
    try:
        try:
            smtp.send_message(message)
        except (smtplib.SMTPResponseException, smtplib.SMTPRecipientsRefused):
            raise
        except (smtplib.SMTPServerDisconnected, OSError) as exc:
            raise DeliveryUnknown("전송 결과를 확인하지 못했습니다. 발송 기록을 먼저 확인하세요.") from exc
    finally:
        smtp.close()


def deliver(con, receipt, options, transmit=send_smtp, retry_reviewed=False):
    sender = normalize_email(options["sender"])
    now = int(time.time())
    token = uuid.uuid4().hex
    with con:
        con.execute("BEGIN IMMEDIATE")
        row = con.execute("SELECT * FROM donations WHERE receipt=?", (receipt,)).fetchone()
        if row is None:
            raise ValueError("입금 확인 기록을 찾을 수 없습니다.")
        if row["state"] == "sent" and not retry_reviewed:
            return "이 거래의 메일은 이미 발송됐습니다."
        if row["state"] == "sending" and now - row["updated"] < 300:
            raise ValueError("이 거래의 메일을 발송 중입니다.")
        if row["state"] in ("uncertain", "sending") and not retry_reviewed:
            raise ValueError("이전 전송 결과를 발송 기록에서 확인하고 재발송을 선택하세요.")
        con.execute("UPDATE donations SET state='sending', updated=?, attempt=? WHERE receipt=?", (now, token, receipt))
    state = "pending"
    try:
        msg = EmailMessage()
        msg["From"], msg["To"] = sender, row["email"]
        msg["Subject"] = "차즘 NAS 후원자 시리얼을 보내드립니다"
        msg["Message-ID"] = "<cz-" + row["mail_id"] + "@" + sender.split("@")[1] + ">"
        msg["Date"] = datetime.now(timezone.utc)
        msg.set_content(mail_body(row))
        transmit(msg, options)
        state = "sent"
    except DeliveryUnknown:
        state = "uncertain"
        raise
    finally:
        with con:
            con.execute("UPDATE donations SET state=?,updated=? WHERE receipt=? AND attempt=?",
                        (state, int(time.time()), receipt, token))
    return "발송 서버가 후원자 메일을 접수했습니다."


mail_fields = ("sender","host","port","security","user")


def saved_options(con, options):
    options = {**options, **{k:str(options[k]).strip() for k in mail_fields}}
    if not options.get("password"):
        row = con.execute("SELECT value FROM settings WHERE name='smtp-secret'").fetchone()
        if row:
            saved = json.loads(user_protect(bytes(row[0]), False))
            if all(options[k] == saved.get(k) for k in mail_fields):
                options["password"] = saved["password"]
    return options


def save_mail_settings(con, options, remember):
    with con:
        con.executemany("INSERT OR REPLACE INTO settings VALUES(?,?)", [(k,options[k]) for k in mail_fields])
        if remember:
            config = {k:options[k] for k in (*mail_fields,"password")}
            con.execute("INSERT OR REPLACE INTO settings VALUES('smtp-secret',?)",
                        (user_protect(json.dumps(config).encode("utf-8"), True),))
        else:
            con.execute("DELETE FROM settings WHERE name='smtp-secret'")


def console_request(con, key, request):
    if request["action"] == "load":
        prefs = dict(con.execute("SELECT name,value FROM settings WHERE name IN ('sender','host','port','security','user')"))
        prefs["remember"] = bool(con.execute("SELECT 1 FROM settings WHERE name='smtp-secret'").fetchone())
        pending = [dict(row) for row in con.execute(
            "SELECT receipt,email,won,state FROM donations WHERE state!='sent' ORDER BY updated DESC LIMIT 100")]
        return {"settings": prefs, "pending": pending}
    action = request["action"]
    if action == "connect":
        options = saved_options(con, request["mail"])
        normalize_email(options["sender"])
        smtp_session(options).close()
        save_mail_settings(con, options, request.get("remember") is True)
        return {"message":"메일 발송 계정 연결을 확인했습니다."}
    if action not in ("send","prepare","mark-sent"):
        raise ValueError("지원하지 않는 작업입니다.")
    receipt = request["receipt"].strip()
    if action == "mark-sent":
        with con:
            updated = con.execute("UPDATE donations SET state='sent', updated=? WHERE receipt=? AND email=? AND state='prepared'",
                                  (int(time.time()), receipt, normalize_email(request["email"])))
            if updated.rowcount != 1:
                raise ValueError("메일을 복사한 거래를 선택하고 발송 완료를 기록하세요.")
        return {"message":"직접 발송한 것으로 기록했습니다."}
    confirm_deposit(con, key, receipt, request["email"], int(request["won"]), request["confirmed"] is True)
    if action == "prepare":
        with con:
            con.execute("BEGIN IMMEDIATE")
            row = con.execute("SELECT * FROM donations WHERE receipt=?", (receipt,)).fetchone()
            if row["state"] == "sending" and int(time.time())-row["updated"] < 300:
                raise ValueError("이 거래의 메일을 발송 중입니다.")
            if row["state"] in ("sent","uncertain","sending") and not request.get("reviewed"):
                raise ValueError("이전 발송 기록을 확인하고 재발송 항목을 선택하세요.")
            con.execute("UPDATE donations SET state='prepared',updated=? WHERE receipt=?", (int(time.time()),receipt))
        return {"body":mail_body(row),"message":"메일 본문을 복사했습니다. 후원자에게 보낸 후 ‘직접 발송 완료’를 누르세요."}
    options = saved_options(con, request["mail"])
    message = deliver(con, receipt, options, retry_reviewed=request["reviewed"] is True)
    # Only persist credentials after a confirmed SMTP operation.
    if message == "발송 서버가 후원자 메일을 접수했습니다.":
        save_mail_settings(con, options, request.get("remember") is True)
    return {"message": message}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--init-key", type=Path, metavar="PUBLIC_FILE")
    parser.add_argument("--console-request", action="store_true")
    args = parser.parse_args()
    directory = Path(os.environ["LOCALAPPDATA"]) / "ChaZeumNAS-Publisher"
    directory.mkdir(parents=True, exist_ok=True)
    adjacent = Path(__file__).with_name("publisher.pub")
    public = args.init_key or (adjacent if adjacent.exists() else Path(__file__).resolve().parents[1] / "vpn/supporter/publisher.pub")
    if args.init_key:
        key_for_operator(directory, public, True)
        print("후원자 시리얼 발급 키와 공개키를 확인했습니다.")
        return
    if args.console_request:
        try:
            key = key_for_operator(directory, public)
            with closing(database(directory / "donations.sqlite3")) as con:
                result = console_request(con, key, json.loads(sys.stdin.buffer.read(65537)))
        except smtplib.SMTPAuthenticationError:
            result = {"error": "발송 계정 인증에 실패했습니다. 계정과 앱 비밀번호를 확인하세요."}
        except (ValueError, DeliveryUnknown) as err:
            result = {"error": str(err)}
        except (smtplib.SMTPException, OSError, sqlite3.Error) as err:
            result = {"error": "발송 또는 기록을 마치지 못했습니다. 설정과 발송 대기를 확인하세요. (" + type(err).__name__ + ")"}
        sys.stdout.buffer.write(json.dumps(result, ensure_ascii=False).encode("utf-8"))
        return
    ps = Path(os.environ["SystemRoot"]) / "System32/WindowsPowerShell/v1.0/powershell.exe"
    script = Path(__file__).with_name("supporter-console.ps1")
    subprocess.run([str(ps), "-NoLogo", "-NoProfile", "-STA", "-File", str(script)],
                   env={**os.environ, "CZ_MAIL_PYTHON":sys.executable, "CZ_MAIL_SCRIPT":str(Path(__file__).resolve())},
                   check=True)


if __name__ == "__main__":
    main()
