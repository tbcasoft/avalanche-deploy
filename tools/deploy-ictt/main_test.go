package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ava-labs/libevm/accounts/abi"
	"github.com/ava-labs/libevm/accounts/abi/bind"
	"github.com/ava-labs/libevm/common"
	"github.com/ava-labs/libevm/common/hexutil"
)

func TestBaseUnits(t *testing.T) {
	tests := []struct {
		supply   string
		decimals uint
		want     string
	}{
		{"100", 18, "100000000000000000000"},
		{"100", 0, "100"},
		{"0", 18, ""},
		{"-1", 18, ""},
		{"1.5", 18, ""},
		{"invalid", 18, ""},
		{"1", 19, ""},
		{"1", 256, ""},
		{strings.Repeat("9", 78), 18, ""},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s/%d", tt.supply, tt.decimals), func(t *testing.T) {
			got, err := baseUnits(tt.supply, tt.decimals)
			if tt.want == "" {
				if err == nil {
					t.Fatal("expected invalid supply or decimals to fail")
				}
			} else if err != nil || got.String() != tt.want {
				t.Fatalf("got %v, %v; want %s", got, err, tt.want)
			}
		})
	}
}

func TestBlockchainID(t *testing.T) {
	valid, err := blockchainID(defaultRemoteBlockchainID)
	if err != nil || valid == (common.Hash{}) {
		t.Fatalf("expected valid L1 blockchain ID: %v", err)
	}
	for _, invalid := range []string{"64812", "", defaultRemoteBlockchainID[:len(defaultRemoteBlockchainID)-1] + "U"} {
		if _, err := blockchainID(invalid); err == nil {
			t.Fatalf("accepted invalid blockchain ID %q", invalid)
		}
	}
}

func TestLoadArtifactRejectsInvalidBytecode(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Example.sol")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"", "0x", "0x__unlinked__", "0xgg"} {
		data := fmt.Sprintf(`{"abi":[],"bytecode":{"object":%q}}`, code)
		if err := os.WriteFile(filepath.Join(dir, "Example.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadArtifact(root, "Example"); err == nil {
			t.Fatalf("accepted invalid bytecode %q", code)
		}
	}
}

func TestConnectPreflight(t *testing.T) {
	for _, scenario := range []string{"valid", "wrong-chain", "warp-disabled", "registry-missing", "version-missing", "messenger-missing"} {
		t.Run(scenario, func(t *testing.T) {
			registry := common.HexToAddress("0x1111111111111111111111111111111111111111")
			messenger := common.HexToAddress("0x2222222222222222222222222222222222222222")
			blockchain := common.HexToHash("0x1234")
			var methods []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					ID     json.RawMessage   `json:"id"`
					Method string            `json:"method"`
					Params []json.RawMessage `json:"params"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				methods = append(methods, request.Method)
				result := "0x"
				switch request.Method {
				case "eth_chainId":
					result = "0xa869"
					if scenario == "wrong-chain" {
						result = "0xa86a"
					}
				case "eth_getCode":
					var addr common.Address
					if err := json.Unmarshal(request.Params[0], &addr); err != nil {
						t.Error(err)
					}
					if !(scenario == "registry-missing" && addr == registry) &&
						!(scenario == "messenger-missing" && addr == messenger) {
						result = "0x6000"
					}
				case "eth_call":
					var call struct {
						To common.Address `json:"to"`
					}
					if err := json.Unmarshal(request.Params[0], &call); err != nil {
						t.Error(err)
					}
					if call.To == common.HexToAddress(warpAddress) {
						if scenario != "warp-disabled" {
							result = blockchain.Hex()
						}
					} else {
						var addr common.Address
						if scenario != "version-missing" {
							addr = messenger
						}
						result = common.BytesToHash(addr.Bytes()).Hex()
					}
				default:
					t.Errorf("unexpected RPC method %s", request.Method)
				}
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(map[string]interface{}{
					"jsonrpc": "2.0", "id": request.ID, "result": result,
				}); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			got, err := connect(context.Background(), server.URL, &bind.TransactOpts{}, big.NewInt(43113), registry, 1)
			if scenario == "valid" {
				if err != nil {
					t.Fatal(err)
				}
				defer got.client.Close()
				if got.blockchain != blockchain {
					t.Fatalf("got blockchain ID %s", got.blockchain)
				}
			} else if err == nil {
				got.client.Close()
				t.Fatalf("preflight accepted %s", scenario)
			}
			for _, method := range methods {
				if strings.HasPrefix(method, "eth_send") {
					t.Fatalf("preflight broadcast a transaction: %s", method)
				}
			}
		})
	}
}

func TestCompiledConstructorArguments(t *testing.T) {
	root := os.Getenv("ICTT_ARTIFACTS")
	if root == "" {
		t.Skip("set ICTT_ARTIFACTS to exercise the compiled Solidity constructor ABIs")
	}
	token, err := loadArtifact(root, "TestToken")
	if err != nil {
		t.Fatal(err)
	}
	home, err := loadArtifact(root, "ERC20TokenHome")
	if err != nil {
		t.Fatal(err)
	}
	remote, err := loadArtifact(root, "ERC20TokenRemote")
	if err != nil {
		t.Fatal(err)
	}
	recipient := common.HexToAddress("0x40fDb5771f2457e48CB2Fab57Fb8720A2fEFc011")
	supply, err := baseUnits("100", 18)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := token.abi.Pack("", "vdn test token", "VDN", uint8(18), supply, recipient); err != nil {
		t.Fatal(err)
	}
	if _, err := home.abi.Pack("", recipient, recipient, big.NewInt(1), recipient, uint8(18)); err != nil {
		t.Fatal(err)
	}
	settings := remoteSettings{
		TeleporterRegistryAddress: recipient, TeleporterManager: recipient,
		MinTeleporterVersion: big.NewInt(1), TokenHomeBlockchainID: [32]byte{1},
		TokenHomeAddress: recipient, TokenHomeDecimals: 18,
	}
	encoded, err := remote.abi.Pack("", settings, "vdn test token", "VDN", uint8(18))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := remote.abi.Constructor.Inputs.Unpack(encoded)
	if err != nil {
		t.Fatal(err)
	}
	got := abi.ConvertType(decoded[0], new(remoteSettings)).(*remoteSettings)
	if got.TokenHomeBlockchainID != settings.TokenHomeBlockchainID || got.TokenHomeAddress != settings.TokenHomeAddress || got.TokenHomeDecimals != 18 {
		t.Fatalf("incorrect remote home settings: %+v", got)
	}
	if _, err := remote.abi.Pack("registerWithHome", feeInfo{Amount: new(big.Int)}); err != nil {
		t.Fatal(err)
	}
	// Verify that the tuple used by the registration poll matches the real contract ABI.
	outputs := home.abi.Methods["getRemoteTokenTransferrerSettings"].Outputs
	packed, err := outputs.Pack(remoteStatus{Registered: true, CollateralNeeded: big.NewInt(0), TokenMultiplier: big.NewInt(1)})
	if err != nil {
		t.Fatal(err)
	}
	values, err := outputs.Unpack(packed)
	if err != nil {
		t.Fatal(err)
	}
	status := abi.ConvertType(values[0], new(remoteStatus)).(*remoteStatus)
	if !status.Registered {
		t.Fatalf("registration state not decoded: %s", hexutil.Encode(packed))
	}
}
