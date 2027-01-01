package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	ethereum "github.com/ava-labs/libevm"
	"github.com/ava-labs/libevm/common"
	"github.com/ava-labs/libevm/core/types"
	"github.com/ava-labs/libevm/crypto"
	"github.com/ava-labs/subnet-evm/accounts/abi/bind"
	"github.com/ava-labs/subnet-evm/accounts/abi/bind/backends"
)

func testConfig(t *testing.T) config {
	t.Helper()
	for _, name := range []string{"SOURCE_PRIVATE_KEY", "WALLET_A_PRIVATE_KEY"} {
		key, err := crypto.GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(name, hex.EncodeToString(crypto.FromECDSA(key)))
	}
	return config{
		rpc: "http://localhost:9650", chainID: "1337",
		walletB: "0x0000000000000000000000000000000000000012",
		name:    "Demo", symbol: "DEMO", supply: "1000", toA: "100", toB: "50",
		timeout: 10 * time.Second,
	}
}

func TestValidate(t *testing.T) {
	c := testConfig(t)
	for _, tt := range []struct {
		name   string
		change func(*config)
	}{
		{"zero supply", func(c *config) { c.supply = "0" }},
		{"negative amount", func(c *config) { c.toA = "-1" }},
		{"fractional amount", func(c *config) { c.toB = "0.5" }},
		{"overflow", func(c *config) { c.supply = new(big.Int).Lsh(big.NewInt(1), 256).String() }},
		{"insufficient supply", func(c *config) { c.toA = "1001" }},
		{"insufficient A balance", func(c *config) { c.toB = "101" }},
		{"invalid B", func(c *config) { c.walletB = "0x1234" }},
		{"zero B", func(c *config) { c.walletB = (common.Address{}).Hex() }},
		{"C-Chain", func(c *config) { c.chainID = "43113" }},
		{"empty RPC", func(c *config) { c.rpc = "" }},
		{"invalid timeout", func(c *config) { c.timeout = 0 }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			invalid := c
			tt.change(&invalid)
			if _, err := validate(invalid); err == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
	v, err := validate(c)
	if err != nil {
		t.Fatal(err)
	}
	c.walletB = v.source.Hex()
	if _, err := validate(c); err == nil {
		t.Fatal("accepted source as wallet B")
	}
	c.walletB = v.walletA.Hex()
	if _, err := validate(c); err == nil {
		t.Fatal("accepted A as wallet B")
	}
	t.Setenv("WALLET_A_PRIVATE_KEY", hex.EncodeToString(crypto.FromECDSA(v.sourceKey)))
	if _, err := validate(c); err == nil {
		t.Fatal("accepted duplicate signing wallets")
	}
	t.Setenv("SOURCE_PRIVATE_KEY", "invalid")
	if _, err := validate(c); err == nil || !strings.Contains(err.Error(), "SOURCE_PRIVATE_KEY") {
		t.Fatalf("invalid key error: %v", err)
	}
}

type miningBackend struct {
	*backends.SimulatedBackend
	sends int
}

func (b *miningBackend) ChainID(context.Context) (*big.Int, error) {
	return big.NewInt(1337), nil
}

func (b *miningBackend) SendTransaction(ctx context.Context, tx *types.Transaction) error {
	if err := b.SimulatedBackend.SendTransaction(ctx, tx); err != nil {
		return err
	}
	b.sends++
	b.Commit(true)
	return nil
}

func TestDemoFlow(t *testing.T) {
	for _, all := range []bool{false, true} {
		t.Run(map[bool]string{false: "partial transfers", true: "entire supply"}[all], func(t *testing.T) {
			c := testConfig(t)
			if all {
				c.toA, c.toB = c.supply, c.supply //set the walletA and walletB addresses
			}
			v, err := validate(c)
			if err != nil {
				t.Fatal(err)
			}
			gasFunds := new(big.Int).Exp(big.NewInt(10), big.NewInt(22), nil)
			b := &miningBackend{SimulatedBackend: backends.NewSimulatedBackend(types.GenesisAlloc{
				v.source:  {Balance: new(big.Int).Set(gasFunds)},
				v.walletA: {Balance: new(big.Int).Set(gasFunds)},
			}, 15_000_000)}
			defer b.Close()
			var out bytes.Buffer
			if err := execute(context.Background(), b, c, v, &out); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			if b.sends != 3 || len(lines) != 7 {
				t.Fatalf("sends=%d output=%s", b.sends, &out)
			}
			var summary map[string]string
			if err := json.Unmarshal([]byte(lines[6]), &summary); err != nil {
				t.Fatal(err)
			}
			source, a, dest := "900", "50", "50"
			if all {
				source, a, dest = "0", "0", "1000"
			}
			if summary["stage"] != "complete" || summary["source_balance"] != source ||
				summary["wallet_a_balance"] != a || summary["wallet_b_balance"] != dest ||
				!common.IsHexAddress(summary["token"]) {
				t.Fatalf("unexpected summary: %v", summary)
			}
			c.chainID = "99999"
			v.chainID = big.NewInt(99999)
			if err := execute(context.Background(), b, c, v, &out); err == nil || !strings.Contains(err.Error(), "chain ID mismatch") {
				t.Fatalf("wrong chain error: %v", err)
			}
			v.chainID = big.NewInt(1337)
			v.walletA = v.walletB
			if err := execute(context.Background(), b, c, v, &out); err == nil || !strings.Contains(err.Error(), "needs native L1 tokens") {
				t.Fatalf("unfunded wallet error: %v", err)
			}
			if b.sends != 3 {
				t.Fatal("preflight failure submitted a transaction")
			}
		})
	}
}

func TestMultiTokenFlow(t *testing.T) {
	for _, all := range []bool{false, true} {
		t.Run(map[bool]string{false: "partial transfers", true: "entire supply"}[all], func(t *testing.T) {
			c := testConfig(t)
			c.multiToken = true
			c.name, c.symbol = "", "" // Multi-token mode uses fixed names and symbols.
			if all {
				c.toA, c.toB = c.supply, c.supply
			}
			v, err := validate(c)
			if err != nil {
				t.Fatal(err)
			}
			gasFunds := new(big.Int).Exp(big.NewInt(10), big.NewInt(22), nil)
			b := &miningBackend{SimulatedBackend: backends.NewSimulatedBackend(types.GenesisAlloc{
				v.source:  {Balance: new(big.Int).Set(gasFunds)},
				v.walletA: {Balance: new(big.Int).Set(gasFunds)},
			}, 15_000_000)}
			defer b.Close()
			var out bytes.Buffer
			if err := execute(context.Background(), b, c, v, &out); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			if b.sends != 7 || len(lines) != 18 {
				t.Fatalf("sends=%d output=%s", b.sends, &out)
			}
			records := make([]map[string]string, len(lines))
			for i, line := range lines {
				if err := json.Unmarshal([]byte(line), &records[i]); err != nil {
					t.Fatal(err)
				}
			}
			addresses := make(map[string]string)
			for i, symbol := range []string{"XSGD", "JPYSC", "KRWSC"} {
				record := records[2*i]
				if record["stage"] != "deployDemoTokenSmartContract_submitted" || record["symbol"] != symbol ||
					!common.IsHexAddress(record["token"]) || common.HexToAddress(record["token"]) == (common.Address{}) {
					t.Fatalf("unexpected deployment: %v", record)
				}
				for _, address := range addresses {
					if address == record["token"] {
						t.Fatal("tokens share a contract address")
					}
				}
				addresses[symbol] = record["token"]
			}
			for i, symbol := range []string{"XSGD", "KRWSC"} {
				for j, stage := range []string{"sourceWallet_to_walletA", "walletA_to_walletB"} {
					record := records[6+4*i+2*j]
					if record["stage"] != stage+"_submitted" || record["symbol"] != symbol || record["token"] != addresses[symbol] {
						t.Fatalf("unexpected transfer order or token: %v", record)
					}
				}
			}
			for i, symbol := range []string{"XSGD", "JPYSC", "KRWSC"} {
				source, a, dest := "900", "50", "50"
				if all {
					source, a, dest = "0", "0", "1000"
				}
				if symbol == "JPYSC" {
					source, a, dest = "1000", "0", "0"
				}
				record := records[14+i]
				if record["stage"] != "token_complete" || record["symbol"] != symbol || record["token"] != addresses[symbol] ||
					record["source_balance"] != source || record["wallet_a_balance"] != a || record["wallet_b_balance"] != dest {
					t.Fatalf("unexpected final balances: %v", record)
				}
			}
			if records[17]["stage"] != "complete" {
				t.Fatalf("missing overall completion: %v", records[17])
			}
		})
	}
}

type receiptBackend struct {
	bind.DeployBackend
	receipt *types.Receipt
	err     error
}

func (b receiptBackend) TransactionReceipt(context.Context, common.Hash) (*types.Receipt, error) {
	return b.receipt, b.err
}

func TestWaitFailures(t *testing.T) {
	tx := types.NewTx(&types.LegacyTx{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, b := range []receiptBackend{
		{receipt: &types.Receipt{Status: types.ReceiptStatusFailed}},
		{},
		{err: errors.New("RPC unavailable")},
		{err: ethereum.NotFound},
	} {
		if err := wait(ctx, b, tx); err == nil {
			t.Fatal("accepted unsuccessful or missing receipt")
		}
	}
}
