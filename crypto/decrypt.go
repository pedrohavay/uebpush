package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"

	"golang.org/x/crypto/hkdf"
)

// DecryptMessage decrypts a Web Push message encrypted with RFC 8291 (aes128gcm).
func DecryptMessage(payload []byte, privateKey *ecdh.PrivateKey, authSecret []byte) ([]byte, error) {
	// Parse aes128gcm header (RFC 8188)
	// [salt: 16][rs: 4][idlen: 1][keyid: N][ciphertext...]
	if len(payload) < 21 {
		return nil, errors.New("payload too short for aes128gcm header")
	}

	salt := payload[:16]
	rs := binary.BigEndian.Uint32(payload[16:20])
	idLen := int(payload[20])

	headerLen := 21 + idLen
	if len(payload) < headerLen {
		return nil, errors.New("payload too short for keyid")
	}

	serverPubKeyBytes := payload[21:headerLen]
	ciphertext := payload[headerLen:]

	if len(serverPubKeyBytes) != 65 {
		return nil, errors.New("server public key must be 65 bytes (uncompressed P-256)")
	}
	_ = rs // record size not needed for single-record messages

	// Parse server's ephemeral public key
	serverPubKey, err := ecdh.P256().NewPublicKey(serverPubKeyBytes)
	if err != nil {
		return nil, errors.New("invalid server public key: " + err.Error())
	}

	// ECDH shared secret
	sharedSecret, err := privateKey.ECDH(serverPubKey)
	if err != nil {
		return nil, errors.New("ECDH failed: " + err.Error())
	}

	// Client public key bytes (uncompressed, 65 bytes)
	clientPubKeyBytes := privateKey.PublicKey().Bytes()

	// Derive IKM: HKDF(auth_secret, shared_secret, "WebPush: info\x00" + client_pub + server_pub, 32)
	authInfo := make([]byte, 0, 13+1+65+65)
	authInfo = append(authInfo, []byte("WebPush: info\x00")...)
	authInfo = append(authInfo, clientPubKeyBytes...)
	authInfo = append(authInfo, serverPubKeyBytes...)

	ikm, err := hkdfExpand(authSecret, sharedSecret, authInfo, 32)
	if err != nil {
		return nil, errors.New("IKM derivation failed: " + err.Error())
	}

	// Derive CEK: HKDF(salt, ikm, "Content-Encoding: aes128gcm\x00", 16)
	cekInfo := []byte("Content-Encoding: aes128gcm\x00")
	cek, err := hkdfExpand(salt, ikm, cekInfo, 16)
	if err != nil {
		return nil, errors.New("CEK derivation failed: " + err.Error())
	}

	// Derive nonce: HKDF(salt, ikm, "Content-Encoding: nonce\x00", 12)
	nonceInfo := []byte("Content-Encoding: nonce\x00")
	nonce, err := hkdfExpand(salt, ikm, nonceInfo, 12)
	if err != nil {
		return nil, errors.New("nonce derivation failed: " + err.Error())
	}

	// Decrypt with AES-128-GCM
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, errors.New("AES cipher creation failed: " + err.Error())
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("GCM creation failed: " + err.Error())
	}

	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, errors.New("GCM decryption failed: " + err.Error())
	}

	// Remove padding: find delimiter byte 0x02 and return everything before it
	for i := len(plaintext) - 1; i >= 0; i-- {
		if plaintext[i] == 0x02 {
			return plaintext[:i], nil
		}
		if plaintext[i] != 0x00 {
			break
		}
	}

	// No delimiter found, return as-is
	return plaintext, nil
}

// DecryptAESGCM decrypts a Web Push message encrypted with the older aesgcm scheme
// (draft-ietf-webpush-encryption). The salt and server public key come from the
// HTTP headers (Encryption and Crypto-Key), not from the payload itself.
func DecryptAESGCM(ciphertext []byte, salt []byte, serverPubKeyBytes []byte, privateKey *ecdh.PrivateKey, authSecret []byte) ([]byte, error) {
	if len(serverPubKeyBytes) != 65 {
		return nil, errors.New("server public key must be 65 bytes (uncompressed P-256)")
	}

	serverPubKey, err := ecdh.P256().NewPublicKey(serverPubKeyBytes)
	if err != nil {
		return nil, errors.New("invalid server public key: " + err.Error())
	}

	sharedSecret, err := privateKey.ECDH(serverPubKey)
	if err != nil {
		return nil, errors.New("ECDH failed: " + err.Error())
	}

	clientPubKeyBytes := privateKey.PublicKey().Bytes()

	// aesgcm uses different key derivation than aes128gcm:
	// Step 1: IKM = HKDF(auth_secret, shared_secret, "Content-Encoding: auth\x00", 32)
	authInfo := []byte("Content-Encoding: auth\x00")
	ikm, err := hkdfExpand(authSecret, sharedSecret, authInfo, 32)
	if err != nil {
		return nil, errors.New("IKM derivation failed: " + err.Error())
	}

	// Step 2: Build context for CEK and nonce:
	// context = "P-256\x00" + uint16(65) + client_pub(65) + uint16(65) + server_pub(65)
	context := make([]byte, 0, 5+2+65+2+65)
	context = append(context, []byte("P-256\x00")...)
	context = append(context, 0x00, 0x41) // uint16 big-endian = 65
	context = append(context, clientPubKeyBytes...)
	context = append(context, 0x00, 0x41) // uint16 big-endian = 65
	context = append(context, serverPubKeyBytes...)

	// Step 3: CEK = HKDF(salt, ikm, "Content-Encoding: aesgcm\x00" + context, 16)
	cekInfo := append([]byte("Content-Encoding: aesgcm\x00"), context...)
	cek, err := hkdfExpand(salt, ikm, cekInfo, 16)
	if err != nil {
		return nil, errors.New("CEK derivation failed: " + err.Error())
	}

	// Step 4: nonce = HKDF(salt, ikm, "Content-Encoding: nonce\x00" + context, 12)
	nonceInfo := append([]byte("Content-Encoding: nonce\x00"), context...)
	nonce, err := hkdfExpand(salt, ikm, nonceInfo, 12)
	if err != nil {
		return nil, errors.New("nonce derivation failed: " + err.Error())
	}

	// Decrypt with AES-128-GCM
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, errors.New("AES cipher creation failed: " + err.Error())
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("GCM creation failed: " + err.Error())
	}

	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, errors.New("GCM decryption failed: " + err.Error())
	}

	// aesgcm padding: first 2 bytes are big-endian padding length, then that many zero bytes
	if len(plaintext) < 2 {
		return plaintext, nil
	}
	padLen := int(binary.BigEndian.Uint16(plaintext[:2]))
	return plaintext[2+padLen:], nil
}

// hkdfExpand performs HKDF extract+expand with SHA-256.
func hkdfExpand(salt, secret, info []byte, length int) ([]byte, error) {
	r := hkdf.New(sha256.New, secret, salt, info)
	out := make([]byte, length)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, err
	}
	return out, nil
}
