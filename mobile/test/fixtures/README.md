# Test fixtures — TEST-ONLY keys / clés de TEST uniquement

`server_*.pem` and `other_*.pem` are throwaway self-signed ECDSA P-256
certificates (SAN `IP:127.0.0.1`, 100-year validity) generated with:

```sh
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
  -keyout key.pem -out cert.pem -days 36500 -subj "/CN=redeck-test-server" \
  -addext "subjectAltName=IP:127.0.0.1"
openssl pkcs8 -topk8 -nocrypt -in key.pem -out key.pem
```

They exist only so the Dart fake server in `test/support/` can serve HTTPS
and the tests can check certificate pinning. **They protect nothing, are
public, and must never be used by the real daemon or any deployment.**

Ces clés servent uniquement aux tests (faux serveur Dart, épinglage TLS).
Elles sont publiques et ne doivent jamais être utilisées ailleurs.
