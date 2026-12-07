package main

import (
	"context"
	"crypto/ecdsa"
	_ "embed"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/ava-labs/avalanchego/ids"
	home "github.com/ava-labs/icm-contracts/abi-bindings/go/ictt/TokenHome/ERC20TokenHome"
	remote "github.com/ava-labs/icm-contracts/abi-bindings/go/ictt/TokenRemote/ERC20TokenRemote"
	registry "github.com/ava-labs/icm-contracts/abi-bindings/go/teleporter/registry/TeleporterRegistry"
	ethereum "github.com/ava-labs/libevm"
	"github.com/ava-labs/libevm/common"
	"github.com/ava-labs/libevm/core/types"
	"github.com/ava-labs/libevm/crypto"
	"github.com/ava-labs/subnet-evm/accounts/abi"
	"github.com/ava-labs/subnet-evm/accounts/abi/bind"
	"github.com/ava-labs/subnet-evm/ethclient"
)

//go:embed artifacts/contracts_FixedSupplyToken_sol_FixedSupplyToken.abi
var tokenABI string

//go:embed artifacts/contracts_FixedSupplyToken_sol_FixedSupplyToken.bin
var tokenBin string

type config struct {
	fujiRPC, l1RPC, homeRegistry, remoteRegistry    string
	homeManager, remoteManager, recipient           string
	name, symbol, supply, l1ChainID, l1BlockchainID string
	timeout, relayTimeout                           time.Duration
}

func main() {
	var c config
	flag.StringVar(&c.fujiRPC, "fuji-rpc", "https://api.avax-test.network/ext/bc/C/rpc", "Fuji C-Chain EVM RPC URL")
	flag.StringVar(&c.l1RPC, "l1-rpc", "", "L1 EVM RPC URL")
	flag.StringVar(&c.l1ChainID, "l1-chain-id", "", "Expected L1 EVM chain ID (decimal)")
	flag.StringVar(&c.l1BlockchainID, "l1-blockchain-id", "", "Expected L1 Avalanche blockchain ID (CB58)")
	flag.StringVar(&c.homeRegistry, "home-registry", "", "Fuji TeleporterRegistry address")
	flag.StringVar(&c.remoteRegistry, "remote-registry", "", "L1 TeleporterRegistry address")
	flag.StringVar(&c.homeManager, "home-manager", "", "Fuji Teleporter manager address")
	flag.StringVar(&c.remoteManager, "remote-manager", "", "L1 Teleporter manager address")
	flag.StringVar(&c.recipient, "recipient", "", "Initial token recipient address")
	flag.StringVar(&c.name, "name", "", "Token name")
	flag.StringVar(&c.symbol, "symbol", "", "Token symbol")
	flag.StringVar(&c.supply, "supply", "", "Initial supply in base units (18 decimals)")
	flag.DurationVar(&c.timeout, "tx-timeout", 5*time.Minute, "Timeout per transaction")
	flag.DurationVar(&c.relayTimeout, "relay-timeout", 10*time.Minute, "Timeout for registration relay")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, c); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// positiveInt returns string value s as an integer.  It interprets in the given base, and returns int value and a boolean indicating success
//
// Args
//
//	s is the string value to convert as an integer.
//	label a user-friendly name of s
func positiveInt(s, label string) (*big.Int, error) {
	n, ok := new(big.Int).SetString(s, 10)
	if !ok || n.Sign() <= 0 || n.BitLen() > 256 {
		return nil, fmt.Errorf("%s must be a positive decimal uint256", label)
	}
	return n, nil
}

// address translates input hex address as a valid Ethereum address.
// Returns a Ethereum account representation as a 20 byte address.
//
// Args:
//
//	s is the hex value to which we will translate to an  Ethereum address.
func address(s, label string) (common.Address, error) {
	if !common.IsHexAddress(s) {
		return common.Address{}, fmt.Errorf("%s must be a nonzero EVM address", label)
	}
	a := common.HexToAddress(s)
	if a == (common.Address{}) {
		return a, fmt.Errorf("%s must be a nonzero EVM address", label)
	}
	return a, nil
}

// privateKey return env as an ECDSA private key.
func privateKey(env string) (*ecdsa.PrivateKey, error) {
	s := strings.TrimPrefix(strings.TrimSpace(os.Getenv(env)), "0x")
	k, err := crypto.HexToECDSA(s)
	if err != nil {
		return nil, fmt.Errorf("%s: invalid private key", env)
	}
	return k, nil
}

func blockchainID(ctx context.Context, client ethereum.ContractCaller) ([32]byte, error) {
	var id [32]byte
	warp := common.HexToAddress("0x0200000000000000000000000000000000000005") //Warp precompile address
	data := crypto.Keccak256([]byte("getBlockchainID()"))[:4]
	result, err := client.CallContract(ctx, ethereum.CallMsg{To: &warp, Data: data}, nil)
	if err != nil {
		return id, fmt.Errorf("call Warp precompile: %w", err)
	}
	if len(result) != len(id) {
		return id, fmt.Errorf("Warp precompile returned %d bytes, expected 32", len(result))
	}
	copy(id[:], result)
	if id == ([32]byte{}) {
		return id, errors.New("Warp precompile returned a zero blockchain ID")
	}
	return id, nil
}

// checkRegistry fetch the TeleporterMessenger implementation the TeleporterRegistry is currently pointing to.
//
// Returns the implementation the registry is currently pointing to.
func checkRegistry(ctx context.Context, client ethclient.Client, addr common.Address) (common.Address, error) {
	code, err := client.CodeAt(ctx, addr, nil)
	if err != nil {
		return common.Address{}, err
	}
	if len(code) == 0 {
		return common.Address{}, errors.New("registry has no contract code")
	}

	r, err := registry.NewTeleporterRegistry(addr, client)
	if err != nil {
		return common.Address{}, err
	}

	opts := &bind.CallOpts{Context: ctx}

	messenger, err := r.GetLatestTeleporter(opts) //fetch who TeleporterMessenger implementation the registry is currently pointing to.

	if err != nil {
		return common.Address{}, fmt.Errorf("read latest Teleporter messenger: %w", err)
	}
	code, err = client.CodeAt(ctx, messenger, nil)
	if err != nil {
		return common.Address{}, err
	}
	if messenger == (common.Address{}) || len(code) == 0 {
		return common.Address{}, errors.New("latest Teleporter messenger has no contract code")
	}
	return messenger, nil
}

func report(stage string, addr common.Address, tx *types.Transaction) {
	fmt.Printf("{\"stage\":%q,\"address\":%q,\"transaction\":%q}\n", stage, addr.Hex(), tx.Hash().Hex())
}

func wait(ctx context.Context, client bind.DeployBackend, tx *types.Transaction, timeout time.Duration) error {
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		receipt, err := client.TransactionReceipt(waitCtx, tx.Hash())
		if err == nil {
			if receipt == nil {
				return fmt.Errorf("transaction %s: empty receipt", tx.Hash())
			}
			if receipt.Status != types.ReceiptStatusSuccessful {
				return fmt.Errorf("transaction %s reverted", tx.Hash())
			}
			return nil
		}
		if !errors.Is(err, ethereum.NotFound) {
			return fmt.Errorf("read transaction %s receipt: %w", tx.Hash(), err)
		}
		select {
		case <-waitCtx.Done():
			return fmt.Errorf("wait for transaction %s: %w", tx.Hash(), waitCtx.Err())
		case <-ticker.C:
		}
	}
}

func run(ctx context.Context, c config) error {
	if c.fujiRPC == "" || c.l1RPC == "" || strings.TrimSpace(c.name) == "" || strings.TrimSpace(c.symbol) == "" || c.timeout <= 0 || c.relayTimeout <= 0 {
		return errors.New("RPC URLs, token name, symbol and positive timeouts are required")
	}
	supply, err := positiveInt(c.supply, "supply")
	if err != nil {
		return err
	}
	expectedL1, err := positiveInt(c.l1ChainID, "l1-chain-id")
	if err != nil {
		return err
	}
	if expectedL1.Cmp(big.NewInt(43113)) == 0 {
		return errors.New("L1 EVM chain ID must differ from Fuji")
	}
	expectedWarp, err := ids.FromString(c.l1BlockchainID)
	if err != nil || expectedWarp == ids.Empty {
		return errors.New("l1-blockchain-id must be a nonzero Avalanche blockchain ID in CB58 format")
	}
	hr, err := address(c.homeRegistry, "home-registry")
	if err != nil {
		return err
	}
	rr, err := address(c.remoteRegistry, "remote-registry")
	if err != nil {
		return err
	}
	hm, err := address(c.homeManager, "home-manager")
	if err != nil {
		return err
	}
	rm, err := address(c.remoteManager, "remote-manager")
	if err != nil {
		return err
	}
	recipient, err := address(c.recipient, "recipient")
	if err != nil {
		return err
	}
	hkey, err := privateKey("FUJI_PRIVATE_KEY")
	if err != nil {
		return err
	}
	rkey, err := privateKey("L1_PRIVATE_KEY")
	if err != nil {
		return err
	}

	hc, err := ethclient.DialContext(ctx, c.fujiRPC) //connects to Fuji rpc endpoint with Context
	if err != nil {
		return fmt.Errorf("connect Fuji: %w", err)
	}
	defer hc.Close()

	rc, err := ethclient.DialContext(ctx, c.l1RPC) //connects to your L1 rpc endpoint with Context
	if err != nil {
		return fmt.Errorf("connect L1: %w", err)
	}
	defer rc.Close()

	hid, err := hc.ChainID(ctx)
	if err != nil {
		return fmt.Errorf("Fuji chain ID: %w", err)
	}
	rid, err := rc.ChainID(ctx)
	if err != nil {
		return fmt.Errorf("L1 chain ID: %w", err)
	}
	if hid.Cmp(big.NewInt(43113)) != 0 || rid.Cmp(expectedL1) != 0 {
		return fmt.Errorf("unexpected EVM chain IDs: Fuji=%s L1=%s", hid, rid)
	}
	hwarp, err := blockchainID(ctx, hc)
	if err != nil {
		return fmt.Errorf("Fuji: %w", err)
	}
	rwarp, err := blockchainID(ctx, rc)
	if err != nil {
		return fmt.Errorf("L1: %w", err)
	}

	if hwarp == rwarp {
		return errors.New("Fuji and L1 have the same Avalanche blockchain ID")
	}
	fujiWarp, err := ids.FromString("yH8D7ThNJkxmtkuv2jgBa4P1Rn3Qpr4pPr7QYNfcdoS6k6HWp") //default Fuji C-chain blockchain ID

	if err != nil {
		return fmt.Errorf("invalid Fuji blockchain ID constant: %w", err)
	}
	if hwarp != [32]byte(fujiWarp) || rwarp != [32]byte(expectedWarp) {
		return fmt.Errorf("unexpected Avalanche blockchain IDs: Fuji=%s L1=%s", ids.ID(hwarp), ids.ID(rwarp))
	}

	currentTeleporterMessengerImplAddrWithinFuji, err := checkRegistry(ctx, hc, hr)
	if err != nil {
		return fmt.Errorf("Fuji registry: %w", err)
	}

	currentTeleporterMessengerImplAddrWithinYourL1, err := checkRegistry(ctx, rc, rr)
	if err != nil {
		return fmt.Errorf("L1 registry: %w", err)
	}

	if currentTeleporterMessengerImplAddrWithinFuji != currentTeleporterMessengerImplAddrWithinYourL1 {
		return fmt.Errorf("latest Teleporter messenger addresses differ: Fuji %s, L1 %s", currentTeleporterMessengerImplAddrWithinFuji, currentTeleporterMessengerImplAddrWithinYourL1)
	}

	fujiTxnSigner, err := bind.NewKeyedTransactorWithChainID(hkey, hid) //create a transaction signer from the FUJI private key
	if err != nil {
		return err
	}
	fujiTxnSigner.Context = ctx

	L1TxnSigner, err := bind.NewKeyedTransactorWithChainID(rkey, rid) //create a transaction signer from your L1 wallet key
	if err != nil {
		return err
	}
	L1TxnSigner.Context = ctx

	parsed, err := abi.JSON(strings.NewReader(tokenABI)) //The token smart contract's JSON blueprint that lets apps and users talk to compiled smart contract bytecode on a blockchain
	if err != nil {
		return err
	}

	bytecode, err := hex.DecodeString(strings.TrimSpace(tokenBin)) //The token smart contract binary?
	if err != nil {
		return err
	}

	//Deploy the token smart contract to the Fuji C-chain.  "recipient" is the destination of the tokens.
	token, tx, _, err := bind.DeployContract(fujiTxnSigner, parsed, bytecode, hc, c.name, c.symbol, recipient, supply)
	if err != nil {
		return fmt.Errorf("deploy token: %w", err)
	}

	report("token_submitted", token, tx)
	if err = wait(ctx, hc, tx, c.timeout); err != nil {
		return err
	}

	homeAddr, tx, homeContract, err := home.DeployERC20TokenHome(fujiTxnSigner, hc, hr, hm, big.NewInt(1), token, 18) //Deploy the TokenHome smart contract on the C-chain
	if err != nil {
		return fmt.Errorf("deploy home: %w", err)
	}
	report("home_submitted", homeAddr, tx)
	if err = wait(ctx, hc, tx, c.timeout); err != nil {
		return err
	}

	remoteAddr, tx, remoteContract, err := remote.DeployERC20TokenRemote(L1TxnSigner, rc, remote.TokenRemoteSettings{ //Deploy the TokenRemote to your L1 chain.
		TeleporterRegistryAddress: rr, TeleporterManager: rm, MinTeleporterVersion: big.NewInt(1),
		TokenHomeBlockchainID: hwarp, TokenHomeAddress: homeAddr, TokenHomeDecimals: 18,
	}, c.name, c.symbol, 18)
	if err != nil {
		return fmt.Errorf("deploy remote: %w", err)
	}
	report("remote_submitted", remoteAddr, tx)
	if err = wait(ctx, rc, tx, c.timeout); err != nil {
		return err
	}

	tx, err = remoteContract.RegisterWithHome(L1TxnSigner, remote.TeleporterFeeInfo{Amount: big.NewInt(0)}) //Invoke the registrWithHome on the TokenRemote contract.
	if err != nil {
		return fmt.Errorf("submit registration: %w", err)
	}
	report("registration_submitted", remoteAddr, tx)
	if err = wait(ctx, rc, tx, c.timeout); err != nil {
		return err
	}

	fmt.Println(`{"stage":"registration_relay_pending"}`)
	relayCtx, cancel := context.WithTimeout(ctx, c.relayTimeout)
	defer cancel()
	for {
		settings, err := homeContract.GetRemoteTokenTransferrerSettings(&bind.CallOpts{Context: relayCtx}, rwarp, remoteAddr)
		if err != nil {
			return fmt.Errorf("check registration: %w", err)
		}
		if settings.Registered {
			fmt.Println(`{"stage":"registration_complete"}`)
			return nil
		}
		select {
		case <-relayCtx.Done():
			return fmt.Errorf("registration not observed on home: %w; check relayer and submitted transaction", relayCtx.Err())
		case <-time.After(5 * time.Second):
		}
	}
}
