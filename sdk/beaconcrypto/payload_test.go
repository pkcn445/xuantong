package beaconcrypto

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// TestDerivePayloadKeyStable 断言载荷密钥派生是确定性的：
// 同一份监听器秘密 + 同一载荷标识 ⇒ 同一载荷密钥（监听器据此复算证明）。
func TestDerivePayloadKeyStable(t *testing.T) {
	secret := bytes.Repeat([]byte{0x11}, 32)
	salt := bytes.Repeat([]byte{0x22}, 16)

	first := DerivePayloadKey(secret, salt)
	second := DerivePayloadKey(secret, salt)
	if !bytes.Equal(first, second) {
		t.Fatal("同一秘密与载荷标识应派生出同一载荷密钥")
	}
	if len(first) != 32 {
		t.Fatalf("载荷密钥长度 = %d，期望 32", len(first))
	}
}

// TestDerivePayloadKeyVaries 断言载荷标识或监听器秘密任一变化，
// 派生出的载荷密钥就不同——两份产物互相冒充不了。
func TestDerivePayloadKeyVaries(t *testing.T) {
	secret := bytes.Repeat([]byte{0x11}, 32)
	other := bytes.Repeat([]byte{0x33}, 32)
	salt := bytes.Repeat([]byte{0x22}, 16)
	otherSalt := bytes.Repeat([]byte{0x44}, 16)

	base := DerivePayloadKey(secret, salt)
	if bytes.Equal(base, DerivePayloadKey(other, salt)) {
		t.Fatal("换监听器秘密不应派生出相同载荷密钥")
	}
	if bytes.Equal(base, DerivePayloadKey(secret, otherSalt)) {
		t.Fatal("换载荷标识不应派生出相同载荷密钥")
	}
}

// TestPayloadProofMaterialLayout 断言覆盖材料的字节布局：
// "vb2-payload" ‖ ts(8,大端) ‖ nonce ‖ beacon_id ‖ session_key。
//
// 布局漂移会让后端算出的证明与监听器复算的证明对不上，
// 表现为"载荷能编译出来却永远上不了线"。
func TestPayloadProofMaterialLayout(t *testing.T) {
	nonce := bytes.Repeat([]byte{0xaa}, 16)
	beaconID := bytes.Repeat([]byte{0xbb}, 16)
	sessionKey := bytes.Repeat([]byte{0xcc}, 32)
	ts := int64(1700000000)

	material := PayloadProofMaterial(ts, nonce, beaconID, sessionKey)

	want := append([]byte(PayloadProofDomain), make([]byte, 8)...)
	binary.BigEndian.PutUint64(want[len(PayloadProofDomain):], uint64(ts))
	want = append(want, nonce...)
	want = append(want, beaconID...)
	want = append(want, sessionKey...)

	if !bytes.Equal(material, want) {
		t.Fatalf("覆盖材料布局不符：\n得到 %x\n期望 %x", material, want)
	}
	if len(material) != len(PayloadProofDomain)+8+16+16+32 {
		t.Fatalf("覆盖材料长度 = %d", len(material))
	}
}

// TestPayloadProofVerify 断言证明的可验证性与绑定性：
// 材料或密钥任一变化都必须校验失败。
func TestPayloadProofVerify(t *testing.T) {
	secret := bytes.Repeat([]byte{0x11}, 32)
	salt := bytes.Repeat([]byte{0x22}, 16)
	key := DerivePayloadKey(secret, salt)

	nonce := bytes.Repeat([]byte{0xaa}, 16)
	beaconID := bytes.Repeat([]byte{0xbb}, 16)
	sessionKey := bytes.Repeat([]byte{0xcc}, 32)
	ts := int64(1700000000)

	material := PayloadProofMaterial(ts, nonce, beaconID, sessionKey)
	proof := PayloadProof(key, material)
	if len(proof) != 32 {
		t.Fatalf("证明长度 = %d，期望 32", len(proof))
	}
	if !VerifyPayloadProof(key, material, proof) {
		t.Fatal("正确证明应校验通过")
	}

	// 时间戳不同：证明不可重放到另一次握手。
	if VerifyPayloadProof(key, PayloadProofMaterial(ts+1, nonce, beaconID, sessionKey), proof) {
		t.Fatal("时间戳不同的证明不应通过")
	}
	// 主机标识不同：不能拿一份证明声明另一个主机身份。
	if VerifyPayloadProof(key, PayloadProofMaterial(ts, nonce, bytes.Repeat([]byte{0xbd}, 16), sessionKey), proof) {
		t.Fatal("主机标识不同的证明不应通过")
	}
	// 会话密钥不同：抓到的证明配不出自己的会话。
	if VerifyPayloadProof(key, PayloadProofMaterial(ts, nonce, beaconID, bytes.Repeat([]byte{0xcd}, 32)), proof) {
		t.Fatal("会话密钥不同的证明不应通过")
	}
	// 载荷密钥不同：别的产物算出的证明不认。
	otherKey := DerivePayloadKey(secret, bytes.Repeat([]byte{0x55}, 16))
	if VerifyPayloadProof(otherKey, material, proof) {
		t.Fatal("载荷密钥不同的证明不应通过")
	}
}

// TestPayloadProofDomainDistinct 断言载荷证明与控制面握手证明
// 使用不同的域分隔前缀，两个证明不能互相套用。
func TestPayloadProofDomainDistinct(t *testing.T) {
	if PayloadProofDomain == "vb2-getlive" {
		t.Fatal("载荷证明不得复用控制面握手证明的域前缀")
	}
	if PayloadProofDomain != "vb2-payload" {
		t.Fatalf("载荷证明域前缀 = %q", PayloadProofDomain)
	}
}
