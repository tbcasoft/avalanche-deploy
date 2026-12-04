package main

import (
	"context"
	"encoding/hex"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	home "github.com/ava-labs/icm-contracts/abi-bindings/go/ictt/TokenHome/ERC20TokenHome"
	remote "github.com/ava-labs/icm-contracts/abi-bindings/go/ictt/TokenRemote/ERC20TokenRemote"
	ethereum "github.com/ava-labs/libevm"
	"github.com/ava-labs/libevm/common"
	"github.com/ava-labs/libevm/core/types"
	"github.com/ava-labs/libevm/crypto"
	"github.com/ava-labs/subnet-evm/accounts/abi"
	"github.com/ava-labs/subnet-evm/accounts/abi/bind"
	"github.com/ava-labs/subnet-evm/accounts/abi/bind/backends"
)

type stubClient struct {
	result  []byte
	err     error
	receipt *types.Receipt
}

func (s stubClient) CodeAt(context.Context, common.Address, *big.Int) ([]byte, error) {
	return nil, nil
}

func (s stubClient) CallContract(context.Context, ethereum.CallMsg, *big.Int) ([]byte, error) {
	return s.result, s.err
}

func (s stubClient) TransactionReceipt(context.Context, common.Hash) (*types.Receipt, error) {
	return s.receipt, s.err
}

func TestBlockchainID(t *testing.T) {
	good := make([]byte, 32)
	good[31] = 3
	for _, tt := range []struct {
		name string
		data []byte
		err  error
		ok   bool
	}{
		{"valid", good, nil, true},
		{"zero", make([]byte, 32), nil, false},
		{"short", []byte{1}, nil, false},
		{"rpc error", nil, errors.New("unavailable"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id, err := blockchainID(context.Background(), stubClient{result: tt.data, err: tt.err})
			if (err == nil) != tt.ok {
				t.Fatalf("id=%x err=%v", id, err)
			}
			if tt.ok && id[31] != 3 {
				t.Fatalf("unexpected id %x", id)
			}
		})
	}
}

func TestWaitRejectsRevertedTransaction(t *testing.T) {
	tx := types.NewTx(&types.LegacyTx{Nonce: 1})
	for _, status := range []uint64{types.ReceiptStatusFailed, types.ReceiptStatusSuccessful} {
		err := wait(context.Background(), stubClient{receipt: &types.Receipt{Status: status}}, tx, time.Second)
		if (err == nil) != (status == types.ReceiptStatusSuccessful) {
			t.Fatalf("status=%d err=%v", status, err)
		}
	}
}

func TestInputValidation(t *testing.T) {
	for _, s := range []string{"", "0", "-1", "1.5", new(big.Int).Lsh(big.NewInt(1), 256).String()} {
		if _, err := positiveInt(s, "value"); err == nil {
			t.Fatalf("accepted invalid value %q", s)
		}
	}
	if _, err := positiveInt("1000000000000000000", "value"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"", "0x0", "0x0000000000000000000000000000000000000000"} {
		if _, err := address(s, "address"); err == nil {
			t.Fatalf("accepted invalid address %q", s)
		}
	}
}

func TestFixedSupplyTokenDeployment(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}

	sender := crypto.PubkeyToAddress(key.PublicKey)
	recipient := common.HexToAddress("0x0000000000000000000000000000000000000012")
	backend := backends.NewSimulatedBackend(types.GenesisAlloc{
		sender: {Balance: new(big.Int).Exp(big.NewInt(10), big.NewInt(25), nil)},
	}, 15_000_000)
	defer backend.Close()
	auth, err := bind.NewKeyedTransactorWithChainID(key, big.NewInt(1337))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := abi.JSON(strings.NewReader(tokenABI))
	if err != nil {
		t.Fatal(err)
	}
	bytecode, err := hex.DecodeString(strings.TrimSpace(tokenBin))
	if err != nil {
		t.Fatal(err)
	}
	supply := big.NewInt(123456)
	_, tx, token, err := bind.DeployContract(auth, parsed, bytecode, backend, "Test Token", "TEST", recipient, supply)
	if err != nil {
		t.Fatal(err)
	}
	backend.Commit(true)
	receipt, err := backend.TransactionReceipt(context.Background(), tx.Hash())
	if err != nil || receipt.Status != types.ReceiptStatusSuccessful {
		t.Fatalf("deployment receipt=%v err=%v", receipt, err)
	}
	var result []interface{}
	if err := token.Call(nil, &result, "balanceOf", recipient); err != nil || result[0].(*big.Int).Cmp(supply) != 0 {
		t.Fatalf("balance=%v err=%v", result, err)
	}
	result = nil
	if err := token.Call(nil, &result, "totalSupply"); err != nil || result[0].(*big.Int).Cmp(supply) != 0 {
		t.Fatalf("supply=%v err=%v", result, err)
	}
	if _, ok := parsed.Methods["mint"]; ok {
		t.Fatal("fixed supply token exposes mint")
	}
}

func TestICMContractConstructors(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	sender := crypto.PubkeyToAddress(key.PublicKey)
	registry := common.HexToAddress("0x1000000000000000000000000000000000000001")
	warp := common.HexToAddress("0x0200000000000000000000000000000000000005")
	// Simple return-value stubs model the registry's latest version and Warp ID.
	backend := backends.NewSimulatedBackend(types.GenesisAlloc{
		sender:   {Balance: new(big.Int).Exp(big.NewInt(10), big.NewInt(25), nil)},
		registry: {Code: common.FromHex("0x600160005260206000f3")},
		warp:     {Code: common.FromHex("0x600260005260206000f3")},
	}, 30_000_000)
	defer backend.Close()
	auth, err := bind.NewKeyedTransactorWithChainID(key, big.NewInt(1337))
	if err != nil {
		t.Fatal(err)
	}
	token := common.HexToAddress("0x1000000000000000000000000000000000000012")
	homeAddr, tx, homeContract, err := home.DeployERC20TokenHome(auth, backend, registry, sender, big.NewInt(1), token, 18)
	if err != nil {
		t.Fatal(err)
	}
	backend.Commit(true)
	receipt, err := backend.TransactionReceipt(context.Background(), tx.Hash())
	if err != nil || receipt.Status != types.ReceiptStatusSuccessful {
		t.Fatalf("home receipt=%v err=%v", receipt, err)
	}
	homeID, err := homeContract.GetBlockchainID(nil)
	if err != nil || homeID[31] != 2 {
		t.Fatalf("home ID=%x err=%v", homeID, err)
	}
	gotToken, err := homeContract.GetTokenAddress(nil)
	if err != nil || gotToken != token {
		t.Fatalf("token=%s err=%v", gotToken, err)
	}
	var otherID [32]byte
	otherID[31] = 3
	_, tx, remoteContract, err := remote.DeployERC20TokenRemote(auth, backend, remote.TokenRemoteSettings{
		TeleporterRegistryAddress: registry, TeleporterManager: sender, MinTeleporterVersion: big.NewInt(1),
		TokenHomeBlockchainID: otherID, TokenHomeAddress: homeAddr, TokenHomeDecimals: 18,
	}, "Test Token", "TEST", 18)
	if err != nil {
		t.Fatal(err)
	}
	backend.Commit(true)
	receipt, err = backend.TransactionReceipt(context.Background(), tx.Hash())
	if err != nil || receipt.Status != types.ReceiptStatusSuccessful {
		t.Fatalf("remote receipt=%v err=%v", receipt, err)
	}
	gotID, err := remoteContract.GetBlockchainID(nil)
	if err != nil || gotID[31] != 2 {
		t.Fatalf("remote ID=%x err=%v", gotID, err)
	}
}
