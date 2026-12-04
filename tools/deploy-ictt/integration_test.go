package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ava-labs/libevm/accounts/abi"
	"github.com/ava-labs/libevm/accounts/abi/bind"
	"github.com/ava-labs/libevm/common"
	"github.com/ava-labs/libevm/crypto"
	"github.com/ava-labs/libevm/ethclient"
)

func TestLocalDeployment(t *testing.T) {
	anvil, artifacts := os.Getenv("ICTT_ANVIL"), os.Getenv("ICTT_ARTIFACTS")
	if anvil == "" || artifacts == "" {
		t.Skip("set ICTT_ANVIL and ICTT_ARTIFACTS to run the two-chain local deployment test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	homeURL, home := startAnvil(t, ctx, anvil, 43113)
	remoteURL, remote := startAnvil(t, ctx, anvil, 64812)
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	deployer := crypto.PubkeyToAddress(key.PublicKey)
	keyFile := filepath.Join(t.TempDir(), "ephemeral.key")
	if err := os.WriteFile(keyFile, []byte(hex.EncodeToString(crypto.FromECDSA(key))), 0600); err != nil {
		t.Fatal(err)
	}
	registry := common.HexToAddress("0x1111111111111111111111111111111111111111")
	messenger := common.HexToAddress("0x2222222222222222222222222222222222222222")
	homeID := common.HexToHash("0x1234")
	remoteID, err := blockchainID(defaultRemoteBlockchainID)
	if err != nil {
		t.Fatal(err)
	}
	// Only the messaging infrastructure is stubbed; all three deployment
	// artifacts execute their real constructors on separate local EVM chains.
	for _, entry := range []struct {
		client *ethclient.Client
		id     common.Hash
	}{{home, homeID}, {remote, remoteID}} {
		rpcCall(t, ctx, entry.client, "anvil_setBalance", deployer, "0x3635c9adc5dea00000")
		rpcCall(t, ctx, entry.client, "anvil_setCode", warpAddress, constantReturnCode(entry.id))
		rpcCall(t, ctx, entry.client, "anvil_setCode", registry, constantReturnCode(common.BytesToHash(messenger.Bytes())))
		rpcCall(t, ctx, entry.client, "anvil_setCode", messenger, constantReturnCode(common.HexToHash("0xabcd")))
	}
	c := config{
		homeRPC: homeURL, remoteRPC: remoteURL, remoteChainID: 64812,
		remoteBlockchainID: defaultRemoteBlockchainID,
		homeRegistry:       registry.Hex(), remoteRegistry: registry.Hex(), version: 1,
		keyFile: keyFile, artifacts: artifacts, output: filepath.Join(t.TempDir(), "deployment.json"),
		name: "vdn test token", symbol: "VDN", decimals: 18, supply: "100",
		recipient: "0x40fDb5771f2457e48CB2Fab57Fb8720A2fEFc011", timeout: time.Minute,
	}
	if err := run(ctx, c); err != nil {
		t.Fatal(err)
	}
	readManifest := func() deployment {
		t.Helper()
		data, err := os.ReadFile(c.output)
		if err != nil {
			t.Fatal(err)
		}
		var d deployment
		if err := json.Unmarshal(data, &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := readManifest()
	if !d.Token.Mined || !d.Home.Mined || !d.Remote.Mined || d.Registered {
		t.Fatalf("unexpected deployment state: %+v", d)
	}
	for _, entry := range []struct {
		client *ethclient.Client
		name   string
		addr   common.Address
		want   string
	}{{home, "TestToken", d.Token.Address, "100000000000000000000"}, {remote, "ERC20TokenRemote", d.Remote.Address, "0"}} {
		a, err := loadArtifact(artifacts, entry.name)
		if err != nil {
			t.Fatal(err)
		}
		result, err := callContract(ctx, entry.client, entry.addr, a.abi, "totalSupply")
		if err != nil || len(result) != 1 || result[0].(*big.Int).String() != entry.want {
			t.Fatalf("%s supply: %v, %v", entry.name, result, err)
		}
		result, err = callContract(ctx, entry.client, entry.addr, a.abi, "balanceOf", d.Recipient)
		if err != nil || len(result) != 1 || result[0].(*big.Int).String() != entry.want {
			t.Fatalf("%s recipient balance: %v, %v", entry.name, result, err)
		}
	}
	nonce, err := home.PendingNonceAt(ctx, deployer)
	if err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, c); err == nil {
		t.Fatal("deployment overwrote an existing manifest")
	}
	after, err := home.PendingNonceAt(ctx, deployer)
	if err != nil || after != nonce {
		t.Fatalf("duplicate deployment sent transactions: %d -> %d, %v", nonce, after, err)
	}
	c.registerOnly = true
	short, stop := context.WithTimeout(ctx, 3*time.Second)
	err = run(short, c)
	stop()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("registration without delivery should time out: %v", err)
	}
	d = readManifest()
	if !d.Registration.Mined || d.Registered {
		t.Fatalf("registration was not saved as sent-but-undelivered: %+v", d)
	}
	registrationHash := d.Registration.Hash

	// Emulate delivery through the public receiver, not by modifying home storage.
	homeArtifact, err := loadArtifact(artifacts, "ERC20TokenHome")
	if err != nil {
		t.Fatal(err)
	}
	messageABI := `[{"type":"function","name":"encode","inputs":[{"type":"tuple","components":[{"name":"messageType","type":"uint8"},{"name":"payload","type":"bytes"}]}],"outputs":[]}]`
	parsed, err := abi.JSON(strings.NewReader(messageABI))
	if err != nil {
		t.Fatal(err)
	}
	payload := append(common.LeftPadBytes(nil, 32), common.LeftPadBytes([]byte{18}, 32)...)
	payload = append(payload, common.LeftPadBytes([]byte{18}, 32)...)
	message, err := parsed.Methods["encode"].Inputs.Pack(struct {
		MessageType uint8
		Payload     []byte
	}{MessageType: 0, Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	auth, err := bind.NewKeyedTransactorWithChainID(key, big.NewInt(43113))
	if err != nil {
		t.Fatal(err)
	}
	auth.Context = ctx
	rpcCall(t, ctx, home, "anvil_setCode", registry, constantReturnCode(common.BytesToHash(deployer.Bytes())))
	contract := bind.NewBoundContract(d.Home.Address, homeArtifact.abi, home, home, home)
	tx, err := contract.Transact(auth, "receiveTeleporterMessage", [32]byte(remoteID), d.Remote.Address, message)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(ctx, home, tx); err != nil {
		t.Fatal(err)
	}
	rpcCall(t, ctx, home, "anvil_setCode", registry, constantReturnCode(common.BytesToHash(messenger.Bytes())))
	if err := run(ctx, c); err != nil {
		t.Fatal(err)
	}
	d = readManifest()
	if !d.Registered || d.Registration.Hash != registrationHash {
		t.Fatalf("registration retry did not reuse existing state: %+v", d)
	}
}

func startAnvil(t *testing.T, ctx context.Context, binary string, chainID uint64) (string, *ethclient.Client) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "--host", "127.0.0.1", "--port", fmt.Sprint(port),
		"--chain-id", fmt.Sprint(chainID), "--hardfork", "shanghai", "--silent")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	url := fmt.Sprintf("http://127.0.0.1:%d", port)
	client, err := ethclient.DialContext(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	ready, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		if id, err := client.ChainID(ready); err == nil && id.Uint64() == chainID {
			return url, client
		}
		select {
		case <-ready.Done():
			t.Fatal("local Anvil RPC did not become ready")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func constantReturnCode(value common.Hash) string {
	return "0x7f" + hex.EncodeToString(value[:]) + "60005260206000f3"
}

func rpcCall(t *testing.T, ctx context.Context, client *ethclient.Client, method string, args ...interface{}) {
	t.Helper()
	if err := client.Client().CallContext(ctx, nil, method, args...); err != nil {
		t.Fatalf("%s: %v", method, err)
	}
}
