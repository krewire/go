# crypt

Go-First standard library symmetric AEAD encryption (`AES-256-GCM`) and `HMAC-SHA256` payload signing with key rotation and TTL support.

## Usage

```go
key, _ := crypt.GenerateKey()
enc, _ := crypt.NewEncrypter(key)

token, _ := enc.EncryptString("secret-value")
plain, _ := enc.DecryptString(token)
```
