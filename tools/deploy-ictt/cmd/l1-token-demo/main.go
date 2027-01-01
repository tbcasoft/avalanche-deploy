package main

import (
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/ava-labs/avalanche-deploy/tools/deploy-ictt/artifacts"
	ethereum "github.com/ava-labs/libevm"
	"github.com/ava-labs/libevm/common"
	"github.com/ava-labs/libevm/core/types"
	"github.com/ava-labs/libevm/crypto"
	"github.com/ava-labs/subnet-evm/accounts/abi"
	"github.com/ava-labs/subnet-evm/accounts/abi/bind"
	"github.com/ava-labs/subnet-evm/ethclient"
)

type config struct {
	rpc, chainID, walletB, name, symbol, supply, toA, toB string
	timeout                                               time.Duration
	multiToken                                            bool
}

type backend interface {
	bind.ContractBackend
	bind.DeployBackend
	ChainID(context.Context) (*big.Int, error)
	BalanceAt(context.Context, common.Address, *big.Int) (*big.Int, error)
}

type inputs struct {
	chainID, supply, toA, toB *big.Int
	source, walletA, walletB  common.Address
	sourceKey, walletAKey     *ecdsa.PrivateKey
}

func main() {
	var c config
	flag.StringVar(&c.rpc, "rpc", "", "Your L1 EVM RPC URL (not Fuji C-Chain)")
	flag.StringVar(&c.chainID, "chain-id", "", "Expected L1 EVM chain ID in decimal")
	flag.StringVar(&c.walletB, "wallet-b", "", "Destination wallet B address; no private key needed")
	flag.StringVar(&c.name, "name", "Demo Token", "ERC-20 name")
	flag.StringVar(&c.symbol, "symbol", "DEMO", "ERC-20 symbol")
	flag.BoolVar(&c.multiToken, "multi-token", false, "Deploy XSGD, JPYSC and KRWSC; transfer XSGD then KRWSC from source to A to B (ignores name and symbol)")
	flag.StringVar(&c.supply, "supply", "1000000000000000000000", "Initial supply in base units (18 decimals)")
	flag.StringVar(&c.toA, "to-a", "100000000000000000000", "Base units to send from source to A")
	flag.StringVar(&c.toB, "to-b", "50000000000000000000", "Base units to send from A to B")
	flag.DurationVar(&c.timeout, "timeout", 5*time.Minute, "Timeout for preflight and each transaction stage")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, c, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func uint256(s, label string) (*big.Int, error) {
	n, ok := new(big.Int).SetString(s, 10)
	if !ok || n.Sign() <= 0 || n.BitLen() > 256 {
		return nil, fmt.Errorf("%s must be a positive decimal uint256", label)
	}
	return n, nil
}

func keyFromEnv(name string) (*ecdsa.PrivateKey, error) {
	key, err := crypto.HexToECDSA(strings.TrimPrefix(strings.TrimSpace(os.Getenv(name)), "0x"))
	if err != nil {
		return nil, fmt.Errorf("%s must contain a valid private key", name)
	}
	return key, nil
}

// validate the configuration.
//
//	rpc, token name, symbol and positive timeout are required
//	chain-id must identify your L1, not Avalanche C-Chain
//	amounts must satisfy supply >= to-a >= to-b > 0
//	existence of evn variables SOURCE_PRIVATE_KEY, and WALLET_A_PRIVATE_KEY.  Since wallet B only receives, we don't need to know it's private key.
func validate(c config) (*inputs, error) {
	if strings.TrimSpace(c.rpc) == "" || (!c.multiToken && (strings.TrimSpace(c.name) == "" || strings.TrimSpace(c.symbol) == "")) || c.timeout <= 0 {
		return nil, errors.New("rpc, token name, symbol and positive timeout are required")
	}
	v := new(inputs)
	for _, field := range []struct {
		value, name string
		target      **big.Int
	}{
		{c.chainID, "chain-id", &v.chainID},
		{c.supply, "supply", &v.supply},
		{c.toA, "to-a", &v.toA},
		{c.toB, "to-b", &v.toB},
	} {
		n, err := uint256(field.value, field.name)
		if err != nil {
			return nil, err
		}
		*field.target = n
	}
	if v.chainID.Cmp(big.NewInt(43113)) == 0 || v.chainID.Cmp(big.NewInt(43114)) == 0 {
		return nil, errors.New("chain-id must identify your L1, not Avalanche C-Chain")
	}
	if v.toA.Cmp(v.supply) > 0 || v.toB.Cmp(v.toA) > 0 {
		return nil, errors.New("amounts must satisfy supply >= to-a >= to-b > 0")
	}
	if !common.IsHexAddress(c.walletB) {
		return nil, errors.New("wallet-b must be a nonzero EVM address")
	}
	v.walletB = common.HexToAddress(c.walletB)
	if v.walletB == (common.Address{}) {
		return nil, errors.New("wallet-b must be a nonzero EVM address")
	}
	var err error
	v.sourceKey, err = keyFromEnv("SOURCE_PRIVATE_KEY")
	if err != nil {
		return nil, err
	}
	v.walletAKey, err = keyFromEnv("WALLET_A_PRIVATE_KEY")
	if err != nil {
		return nil, err
	}
	v.source = crypto.PubkeyToAddress(v.sourceKey.PublicKey)
	v.walletA = crypto.PubkeyToAddress(v.walletAKey.PublicKey)
	if v.source == v.walletA || v.source == v.walletB || v.walletA == v.walletB {
		return nil, errors.New("source, wallet A and wallet B must be distinct")
	}
	return v, nil
}

func run(ctx context.Context, c config, out io.Writer) error {
	v, err := validate(c)
	if err != nil {
		return err
	}
	dialCtx, cancel := context.WithTimeout(ctx, c.timeout)
	client, err := ethclient.DialContext(dialCtx, c.rpc)
	cancel()
	if err != nil {
		return fmt.Errorf("connect L1 RPC: %w", err)
	}
	defer client.Close()
	return execute(ctx, client, c, v, out)
}

// execute performs:
//
//	Deploy demo token contracts to your L1 (all supplies go to source).
//	Transfer from source wallet --> walletA via invoking smart contract transfer() behavior.
//	Check source wallet and walletA balance after transfer.
//	Transfer from walletA --> walletB via invoking smart contract transfer() behavior.
//	Check walletA and walletB balance after transfer.
func execute(ctx context.Context, client backend, c config, v *inputs, out io.Writer) error {
	preCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	actual, err := client.ChainID(preCtx)
	if err != nil {
		return fmt.Errorf("read chain ID: %w", err)
	}
	if actual.Cmp(v.chainID) != 0 {
		return fmt.Errorf("chain ID mismatch: RPC reports %s, expected %s", actual, v.chainID)
	}
	for _, wallet := range []common.Address{v.source, v.walletA} {
		balance, err := client.BalanceAt(preCtx, wallet, nil)
		if err != nil {
			return fmt.Errorf("read native balance for %s: %w", wallet, err)
		}
		if balance.Sign() <= 0 {
			return fmt.Errorf("wallet %s needs native L1 tokens for gas. Fee for txn on your L1 is not paid using test AVAX; rather, it’s paid using the native token you declared for your L1.",
				wallet)
		}
	}
	cancel()
	parsed, err := abi.JSON(strings.NewReader(artifacts.TokenABI)) //parsing the Golang binding of the demo token smart contract.
	if err != nil {
		return fmt.Errorf("parse embedded token ABI: %w", err)
	}
	bytecode, err := hex.DecodeString(strings.TrimSpace(artifacts.TokenBin))
	if err != nil {
		return fmt.Errorf("decode embedded token bytecode: %w", err)
	}
	encoder := json.NewEncoder(out)

	type token struct {
		name, symbol string
		address      common.Address
		contract     *bind.BoundContract
		transfer     bool
	}
	tokens := []token{{name: c.name, symbol: c.symbol, transfer: true}}
	if c.multiToken {
		tokens = []token{
			{name: "XSGD", symbol: "XSGD", transfer: true},
			{name: "JPYSC", symbol: "JPYSC"},
			{name: "KRWSC", symbol: "KRWSC", transfer: true},
		}
	}

	//Declaring in-line function template.  Actual "send()" implementation will be passed in when template is invoked later on.
	stage := func(t *token, label string, key *ecdsa.PrivateKey, send func(*bind.TransactOpts) (*types.Transaction, error)) error {
		stageCtx, cancel := context.WithTimeout(ctx, c.timeout)
		defer cancel()
		auth, err := bind.NewKeyedTransactorWithChainID(key, v.chainID) //binding wallet key with our L1 chain.
		if err != nil {
			return err
		}
		auth.Context = stageCtx
		tx, err := send(auth)
		if err != nil {
			return fmt.Errorf("%s: submit: %w", label, err)
		}
		if err := encoder.Encode(map[string]string{
			"stage": label + "_submitted", "token": t.address.Hex(), "symbol": t.symbol, "transaction": tx.Hash().Hex(),
		}); err != nil {
			return fmt.Errorf("%s: record submitted transaction %s: %w", label, tx.Hash(), err)
		}
		if err := wait(stageCtx, client, tx); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		if err := encoder.Encode(map[string]string{"stage": label + "_confirmed", "token": t.address.Hex(), "symbol": t.symbol, "transaction": tx.Hash().Hex()}); err != nil {
			return fmt.Errorf("%s: record confirmation: %w", label, err)
		}
		return nil
	}

	//Invoking the deployed demo token smart contract's balanceOf() to validate a wallet balance after each stage.  Declaring in-line function template.
	check := func(t *token, expected ...*big.Int) error {
		checkCtx, cancel := context.WithTimeout(ctx, c.timeout)
		defer cancel()
		for i, wallet := range []common.Address{v.source, v.walletA, v.walletB} {
			var result []interface{}
			if err := t.contract.Call(&bind.CallOpts{Context: checkCtx}, &result, "balanceOf", wallet); err != nil {
				return fmt.Errorf("#### error reading token balance for wallet %s: %w", wallet, err)
			}
			if len(result) != 1 {
				return fmt.Errorf("#### unexpected balanceOf result for wallet: %s", wallet)
			}
			balance, ok := result[0].(*big.Int)
			if !ok || balance.Cmp(expected[i]) != 0 {
				return fmt.Errorf("#### unexpected token balance for wallet: %s, got: %v, expected: %s", wallet, result[0], expected[i])
			}
			/**
			The value is in base units: for this token, divide by 10^18 to get whole-token units. This is the ERC-20 balance, not the native gas balance.
			*/
			fmt.Fprintf(os.Stderr, "**** %s balance check passed for wallet: %s, token balance: %s ****\n",
				t.symbol, wallet, new(big.Rat).SetFrac(balance, new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)).FloatString(18))
		}
		return nil
	}
	for i := range tokens {
		t := &tokens[i]
		if err := stage(t, "deployDemoTokenSmartContract", v.sourceKey, func(auth *bind.TransactOpts) (*types.Transaction, error) {
			var tx *types.Transaction
			var err error
			t.address, tx, t.contract, err = bind.DeployContract(auth, parsed, bytecode, client, t.name, t.symbol, v.source, v.supply)
			return tx, err
		}); err != nil {
			return fmt.Errorf("%s: %w", t.symbol, err)
		}
		fmt.Fprint(os.Stderr, "#### Minted Balance Check ####\n")
		if err := check(t, v.supply, new(big.Int), new(big.Int)); err != nil {
			return fmt.Errorf("%s: %w", t.symbol, err)
		}
		fmt.Fprintln(os.Stderr)
	}

	for i := range tokens {
		t := &tokens[i]
		if !t.transfer {
			continue
		}
		if err := stage(t, "sourceWallet_to_walletA", v.sourceKey, func(auth *bind.TransactOpts) (*types.Transaction, error) {
			return t.contract.Transact(auth, "transfer", v.walletA, v.toA)
		}); err != nil {
			return fmt.Errorf("%s: %w", t.symbol, err)
		}

		sourceBalance := new(big.Int).Sub(v.supply, v.toA)
		fmt.Fprint(os.Stderr, "#### SourceWallet --> WalletA Transferred.  Balance Check ####\n")
		if err := check(t, sourceBalance, v.toA, new(big.Int)); err != nil {
			return fmt.Errorf("%s: %w", t.symbol, err)
		}
		fmt.Fprintln(os.Stderr)

		if err := stage(t, "walletA_to_walletB", v.walletAKey, func(auth *bind.TransactOpts) (*types.Transaction, error) {
			return t.contract.Transact(auth, "transfer", v.walletB, v.toB)
		}); err != nil {
			return fmt.Errorf("%s: %w", t.symbol, err)
		}

		aBalance := new(big.Int).Sub(v.toA, v.toB)
		fmt.Fprint(os.Stderr, "#### WalletA --> WalletB Transferred.  Balance Check ####\n")
		if err := check(t, sourceBalance, aBalance, v.toB); err != nil {
			return fmt.Errorf("%s: %w", t.symbol, err)
		}
		fmt.Fprintln(os.Stderr)
	}

	for i := range tokens {
		t := &tokens[i]
		sourceBalance, aBalance, bBalance := new(big.Int).Set(v.supply), new(big.Int), new(big.Int)
		if t.transfer {
			sourceBalance.Sub(v.supply, v.toA)
			aBalance.Sub(v.toA, v.toB)
			bBalance.Set(v.toB)
		}
		fmt.Fprint(os.Stderr, "#### Flow Completed, final balance Check ####\n")
		if err := check(t, sourceBalance, aBalance, bBalance); err != nil {
			return fmt.Errorf("%s: %w", t.symbol, err)
		}
		label := "complete"
		if c.multiToken {
			label = "token_complete"
		}
		if err := encoder.Encode(map[string]string{
			"stage": label, "token": t.address.Hex(), "symbol": t.symbol, "chain_id": actual.String(),
			"source": v.source.Hex(), "wallet_a": v.walletA.Hex(), "wallet_b": v.walletB.Hex(),
			"source_balance": sourceBalance.String(), "wallet_a_balance": aBalance.String(), "wallet_b_balance": bBalance.String(),
		}); err != nil {
			return fmt.Errorf("record completion: %w", err)
		}
	}
	if c.multiToken {
		if err := encoder.Encode(map[string]string{"stage": "complete", "chain_id": actual.String()}); err != nil {
			return fmt.Errorf("record completion: %w", err)
		}
	}
	return nil
}

func wait(ctx context.Context, client bind.DeployBackend, tx *types.Transaction) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		receipt, err := client.TransactionReceipt(ctx, tx.Hash())
		if err == nil {
			if receipt == nil || receipt.Status != types.ReceiptStatusSuccessful {
				return fmt.Errorf("transaction %s failed or returned an empty receipt", tx.Hash())
			}
			return nil
		}
		if !errors.Is(err, ethereum.NotFound) {
			return fmt.Errorf("read receipt for %s: %w", tx.Hash(), err)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for transaction %s: %w", tx.Hash(), ctx.Err())
		case <-ticker.C:
		}
	}
}
