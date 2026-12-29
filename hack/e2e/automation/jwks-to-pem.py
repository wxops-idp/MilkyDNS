"""Turn a cluster's public ServiceAccount keys, `kubectl get --raw /openid/v1/jwks` on stdin, into the PEM that OpenBao takes. Only RSA keys."""
import base64
import json
import sys


def der(tag: int, body: bytes) -> bytes:
    size = len(body)
    length = bytes([size]) if size < 128 else (lambda b: bytes([0x80 | len(b)]) + b)(size.to_bytes((size.bit_length() + 7) // 8, "big"))
    return bytes([tag]) + length + body


def integer(value: str) -> bytes:
    raw = base64.urlsafe_b64decode(value + "=" * (-len(value) % 4))
    return der(0x02, (b"\0" if raw[0] & 0x80 else b"") + raw)


RSA = der(0x30, bytes.fromhex("06092a864886f70d010101") + b"\x05\x00")
for key in json.load(sys.stdin)["keys"]:
    if key["kty"] != "RSA":
        sys.exit(f"cannot convert a key of type {key['kty']}")
    public = der(0x30, RSA + der(0x03, b"\0" + der(0x30, integer(key["n"]) + integer(key["e"]))))
    text = base64.b64encode(public).decode()
    print("-----BEGIN PUBLIC KEY-----", *[text[i : i + 64] for i in range(0, len(text), 64)], "-----END PUBLIC KEY-----", sep="\n")
