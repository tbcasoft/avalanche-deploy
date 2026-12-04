package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ava-labs/libevm/accounts/abi"
	"github.com/ava-labs/libevm/accounts/abi/bind"
	"github.com/ava-labs/libevm/common"
	"github.com/ava-labs/libevm/common/hexutil"
	"github.com/ava-labs/libevm/core/types"
	"github.com/ava-labs/libevm/crypto"
	"github.com/ava-labs/libevm/ethclient"
	"github.com/mr-tron/base58/base58"
)

const (
	defaultRemoteBlockchainID = "2hcLrn5S2zRWU56ddAJhzYy5DFopEhKsK3p1JgSWG3pYiyjDYT"
	warpAddress               = "0x0200000000000000000000000000000000000005"
	warpABI                   = `[{"type":"function","name":"getBlockchainID","stateMutability":"view","inputs":[],"outputs":[{"type":"bytes32"}]}]`
	registryABI               = `[{"type":"function","name":"getTeleporterFromVersion","stateMutability":"view","inputs":[{"type":"uint256"}],"outputs":[{"type":"address"}]}]`
)

type config struct {
	homeRPC, remoteRPC, remoteBlockchainID string
	homeRegistry, remoteRegistry           string
	keyFile, artifacts, output, manager    string
	name, symbol, supply, recipient        string
	decimals                               uint
	remoteChainID, version                 uint64
	registerOnly                           bool
	timeout                                time.Duration
}

type artifact struct {
	ABI      json.RawMessage `json:"abi"`
	Bytecode struct {
		Object string `json:"object"`
	} `json:"bytecode"`
}

type contractArtifact struct {
	abi      abi.ABI
	bytecode []byte
}

type transaction struct {
	Address common.Address `json:"address"`
	Hash    common.Hash    `json:"transaction_hash"`
	Mined   bool           `json:"mined"`
}

type deployment struct {
	HomeChainID        string         `json:"home_evm_chain_id"`
	RemoteChainID      string         `json:"remote_evm_chain_id"`
	HomeBlockchainID   common.Hash    `json:"home_blockchain_id"`
	RemoteBlockchainID common.Hash    `json:"remote_blockchain_id"`
	HomeRegistry       common.Address `json:"home_registry"`
	RemoteRegistry     common.Address `json:"remote_registry"`
	Manager            common.Address `json:"teleporter_manager"`
	MinVersion         uint64         `json:"min_teleporter_version"`
	Name               string         `json:"token_name"`
	Symbol             string         `json:"token_symbol"`
	Decimals           uint8          `json:"token_decimals"`
	Supply             string         `json:"initial_supply_base_units"`
	Recipient          common.Address `json:"initial_supply_recipient"`
	Token              transaction    `json:"token"`
	Home               transaction    `json:"home"`
	Remote             transaction    `json:"remote"`
	Registration       transaction    `json:"registration"`
	Registered         bool           `json:"registered"`
}

type chain struct {
	client     *ethclient.Client
	auth       *bind.TransactOpts
	blockchain common.Hash
}

type remoteSettings struct {
	TeleporterRegistryAddress common.Address
	TeleporterManager         common.Address
	MinTeleporterVersion      *big.Int
	TokenHomeBlockchainID     [32]byte
	TokenHomeAddress          common.Address
	TokenHomeDecimals         uint8
}

type feeInfo struct {
	FeeTokenAddress common.Address
	Amount          *big.Int
}

func main() {
	var c config
	flag.StringVar(&c.homeRPC, "home-rpc", "https://api.avax-test.network/ext/bc/C/rpc", "Fuji C-Chain EVM RPC")
	flag.StringVar(&c.remoteRPC, "remote-rpc", "http://13.58.125.163:9650/ext/bc/"+defaultRemoteBlockchainID+"/rpc", "Fuji L1 EVM RPC")
	flag.Uint64Var(&c.remoteChainID, "remote-evm-chain-id", 64812, "Expected L1 EVM chain ID (not the Avalanche blockchain ID)")
	flag.StringVar(&c.remoteBlockchainID, "remote-blockchain-id", defaultRemoteBlockchainID, "Expected L1 Avalanche blockchain ID (CB58)")
	flag.StringVar(&c.homeRegistry, "home-registry", "", "Existing Fuji C-Chain TeleporterRegistry address (required)")
	flag.StringVar(&c.remoteRegistry, "remote-registry", "", "Existing L1 TeleporterRegistry address (required)")
	flag.Uint64Var(&c.version, "min-teleporter-version", 1, "Teleporter version required on both chains")
	flag.StringVar(&c.manager, "manager", "", "Teleporter manager EVM address (default: deployer)")
	flag.StringVar(&c.keyFile, "private-key-file", "", "File containing a hex EVM private key (required; never printed)")
	flag.StringVar(&c.artifacts, "artifacts", "out", "Foundry artifact directory")
	flag.StringVar(&c.output, "output", "deployment.json", "Deployment manifest; must not exist for a new deployment")
	flag.StringVar(&c.name, "name", "vdn test token", "Token name")
	flag.StringVar(&c.symbol, "symbol", "VDN", "Token symbol")
	flag.UintVar(&c.decimals, "decimals", 18, "Token decimals (0-18, as required by ICTT)")
	flag.StringVar(&c.supply, "initial-supply", "100", "Initial supply in whole tokens (positive integer)")
	flag.StringVar(&c.recipient, "recipient", "0x40fDb5771f2457e48CB2Fab57Fb8720A2fEFc011", "Initial supply recipient EVM address")
	flag.BoolVar(&c.registerOnly, "register-only", false, "Read manifest, register the remote with home, and wait for relaying")
	flag.DurationVar(&c.timeout, "timeout", 10*time.Minute, "Overall RPC, transaction mining, and registration timeout")
	flag.Parse()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	ctx, deadline := context.WithTimeout(ctx, c.timeout)
	defer deadline()
	if err := run(ctx, c); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, c config) error {
	if c.timeout <= 0 || c.remoteChainID == 0 || c.remoteChainID == 43113 || c.version == 0 {
		return errors.New("timeout, remote chain ID, and Teleporter version must be positive; remote cannot be Fuji C-Chain")
	}
	homeRegistry, err := address(c.homeRegistry)
	if err != nil {
		return fmt.Errorf("home-registry: %w", err)
	}
	remoteRegistry, err := address(c.remoteRegistry)
	if err != nil {
		return fmt.Errorf("remote-registry: %w", err)
	}
	expectedRemote, err := blockchainID(c.remoteBlockchainID)
	if err != nil {
		return err
	}
	supply, err := baseUnits(c.supply, c.decimals)
	if err != nil {
		return err
	}
	recipient, err := address(c.recipient)
	if err != nil {
		return fmt.Errorf("recipient: %w", err)
	}
	if strings.TrimSpace(c.name) == "" || strings.TrimSpace(c.symbol) == "" {
		return errors.New("token name and symbol must not be empty")
	}
	// Load every artifact before broadcasting any transaction.
	tokenArtifact, err := loadArtifact(c.artifacts, "TestToken")
	if err != nil {
		return err
	}
	homeArtifact, err := loadArtifact(c.artifacts, "ERC20TokenHome")
	if err != nil {
		return err
	}
	remoteArtifact, err := loadArtifact(c.artifacts, "ERC20TokenRemote")
	if err != nil {
		return err
	}
	keyBytes, err := os.ReadFile(c.keyFile)
	if err != nil {
		return fmt.Errorf("read private-key-file: %w", err)
	}
	key, err := crypto.HexToECDSA(strings.TrimPrefix(strings.TrimSpace(string(keyBytes)), "0x"))
	if err != nil {
		return errors.New("private-key-file must contain a valid hex EVM private key")
	}
	homeAuth, err := bind.NewKeyedTransactorWithChainID(key, big.NewInt(43113))
	if err != nil {
		return err
	}
	remoteAuth, err := bind.NewKeyedTransactorWithChainID(key, new(big.Int).SetUint64(c.remoteChainID))
	if err != nil {
		return err
	}
	homeAuth.Context, remoteAuth.Context = ctx, ctx
	manager := homeAuth.From
	if c.manager != "" {
		manager, err = address(c.manager)
		if err != nil {
			return fmt.Errorf("manager: %w", err)
		}
	}
	home, err := connect(ctx, c.homeRPC, homeAuth, big.NewInt(43113), homeRegistry, c.version)
	if err != nil {
		return fmt.Errorf("home preflight: %w", err)
	}
	defer home.client.Close()
	remote, err := connect(ctx, c.remoteRPC, remoteAuth, new(big.Int).SetUint64(c.remoteChainID), remoteRegistry, c.version)
	if err != nil {
		return fmt.Errorf("remote preflight: %w", err)
	}
	defer remote.client.Close()
	if remote.blockchain != expectedRemote || home.blockchain == remote.blockchain {
		return errors.New("L1 Warp blockchain ID does not match --remote-blockchain-id, or both endpoints are the same blockchain")
	}
	if c.registerOnly {
		return register(ctx, c, home, remote, homeArtifact, remoteArtifact, homeRegistry, remoteRegistry)
	}

	d := deployment{
		HomeChainID: "43113", RemoteChainID: fmt.Sprint(c.remoteChainID),
		HomeBlockchainID: home.blockchain, RemoteBlockchainID: remote.blockchain,
		HomeRegistry: homeRegistry, RemoteRegistry: remoteRegistry,
		Manager: manager, MinVersion: c.version,
		Name: c.name, Symbol: c.symbol, Decimals: uint8(c.decimals),
		Supply: supply.String(), Recipient: recipient,
	}
	file, err := os.OpenFile(c.output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("create manifest (never overwrite a prior deployment): %w", err)
	}
	defer file.Close()
	save := func() error { return saveManifest(file, &d) }
	if err := save(); err != nil {
		return err
	}
	if err := deploy(ctx, home, tokenArtifact, &d.Token, save, c.name, c.symbol, d.Decimals, supply, recipient); err != nil {
		return fmt.Errorf("deploy test token: %w", err)
	}
	if err := deploy(ctx, home, homeArtifact, &d.Home, save, homeRegistry, manager, new(big.Int).SetUint64(c.version), d.Token.Address, d.Decimals); err != nil {
		return fmt.Errorf("deploy home: %w", err)
	}
	settings := remoteSettings{
		TeleporterRegistryAddress: remoteRegistry, TeleporterManager: manager,
		MinTeleporterVersion:  new(big.Int).SetUint64(c.version),
		TokenHomeBlockchainID: [32]byte(home.blockchain), TokenHomeAddress: d.Home.Address,
		TokenHomeDecimals: d.Decimals,
	}
	if err := deploy(ctx, remote, remoteArtifact, &d.Remote, save, settings, c.name, c.symbol, d.Decimals); err != nil {
		return fmt.Errorf("deploy remote: %w", err)
	}
	fmt.Printf("Contracts deployed; manifest: %s\nToken: %s\nHome: %s\nRemote: %s\nRun again with --register-only and the same chain/registry/output flags after configuring the relayer.\n",
		c.output, d.Token.Address, d.Home.Address, d.Remote.Address)
	return nil
}

func address(s string) (common.Address, error) {
	if !common.IsHexAddress(s) || common.HexToAddress(s) == (common.Address{}) {
		return common.Address{}, errors.New("expected a nonzero 0x EVM address")
	}
	return common.HexToAddress(s), nil
}

func baseUnits(s string, decimals uint) (*big.Int, error) {
	if decimals > 18 {
		return nil, errors.New("decimals must be between 0 and 18, as required by ICTT")
	}
	amount, ok := new(big.Int).SetString(s, 10)
	if !ok || amount.Sign() <= 0 {
		return nil, errors.New("initial-supply must be a positive whole-token integer")
	}
	amount.Mul(amount, new(big.Int).Exp(big.NewInt(10), new(big.Int).SetUint64(uint64(decimals)), nil))
	if amount.BitLen() > 256 {
		return nil, errors.New("initial supply in base units exceeds uint256")
	}
	return amount, nil
}

func blockchainID(s string) (common.Hash, error) {
	raw, err := base58.Decode(s)
	if err != nil || len(raw) != 36 {
		return common.Hash{}, errors.New("remote-blockchain-id must be a CB58 Avalanche blockchain ID, not an EVM chain ID")
	}
	checksum := sha256.Sum256(raw[:32])
	if string(raw[32:]) != string(checksum[28:]) {
		return common.Hash{}, errors.New("remote-blockchain-id has an invalid CB58 checksum")
	}
	return common.BytesToHash(raw[:32]), nil
}

func loadArtifact(root, name string) (contractArtifact, error) {
	path := filepath.Join(root, name+".sol", name+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return contractArtifact{}, fmt.Errorf("read artifact %s (run forge build first): %w", path, err)
	}
	var a artifact
	if err := json.Unmarshal(data, &a); err != nil {
		return contractArtifact{}, fmt.Errorf("decode artifact %s: %w", path, err)
	}
	parsed, err := abi.JSON(strings.NewReader(string(a.ABI)))
	if err != nil {
		return contractArtifact{}, fmt.Errorf("decode ABI %s: %w", path, err)
	}
	code, err := hexutil.Decode(a.Bytecode.Object)
	if err != nil || len(code) == 0 {
		return contractArtifact{}, fmt.Errorf("artifact %s has missing, invalid, or unlinked deployment bytecode", path)
	}
	return contractArtifact{abi: parsed, bytecode: code}, nil
}

func connect(ctx context.Context, url string, auth *bind.TransactOpts, expectedID *big.Int, registry common.Address, version uint64) (*chain, error) {
	client, err := ethclient.DialContext(ctx, url)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			client.Close()
		}
	}()
	id, err := client.ChainID(ctx)
	if err != nil {
		return nil, err
	}
	if id.Cmp(expectedID) != 0 {
		return nil, fmt.Errorf("unexpected EVM chain ID %s; expected %s", id, expectedID)
	}
	result, err := call(ctx, client, common.HexToAddress(warpAddress), warpABI, "getBlockchainID")
	if err != nil {
		return nil, fmt.Errorf("Warp precompile must be enabled: %w", err)
	}
	if len(result) != 1 {
		return nil, errors.New("invalid Warp getBlockchainID result")
	}
	blockchain, okID := result[0].([32]byte)
	if !okID || blockchain == [32]byte{} {
		return nil, errors.New("Warp returned an invalid blockchain ID")
	}
	if err := requireCode(ctx, client, registry); err != nil {
		return nil, fmt.Errorf("TeleporterRegistry: %w", err)
	}
	result, err = call(ctx, client, registry, registryABI, "getTeleporterFromVersion", new(big.Int).SetUint64(version))
	if err != nil {
		return nil, fmt.Errorf("registry must support Teleporter version %d: %w", version, err)
	}
	if len(result) != 1 {
		return nil, errors.New("invalid TeleporterRegistry result")
	}
	messenger, okAddress := result[0].(common.Address)
	if !okAddress || messenger == (common.Address{}) {
		return nil, errors.New("registry returned an invalid TeleporterMessenger")
	}
	if err := requireCode(ctx, client, messenger); err != nil {
		return nil, fmt.Errorf("TeleporterMessenger: %w", err)
	}
	ok = true
	return &chain{client: client, auth: auth, blockchain: common.Hash(blockchain)}, nil
}

func requireCode(ctx context.Context, client *ethclient.Client, addr common.Address) error {
	code, err := client.CodeAt(ctx, addr, nil)
	if err != nil {
		return err
	}
	if len(code) == 0 {
		return fmt.Errorf("no contract code at %s", addr)
	}
	return nil
}

func call(ctx context.Context, client *ethclient.Client, addr common.Address, jsonABI, method string, args ...interface{}) ([]interface{}, error) {
	parsed, err := abi.JSON(strings.NewReader(jsonABI))
	if err != nil {
		return nil, err
	}
	return callContract(ctx, client, addr, parsed, method, args...)
}

func callContract(ctx context.Context, client *ethclient.Client, addr common.Address, parsed abi.ABI, method string, args ...interface{}) ([]interface{}, error) {
	bound := bind.NewBoundContract(addr, parsed, client, client, client)
	var result []interface{}
	err := bound.Call(&bind.CallOpts{Context: ctx}, &result, method, args...)
	return result, err
}

func deploy(ctx context.Context, c *chain, a contractArtifact, record *transaction, save func() error, args ...interface{}) error {
	addr, tx, _, err := bind.DeployContract(c.auth, a.abi, a.bytecode, c.client, args...)
	if err != nil {
		return err
	}
	*record = transaction{Address: addr, Hash: tx.Hash()}
	fmt.Printf("Broadcast deployment: %s (address %s)\n", tx.Hash(), addr)
	if err := save(); err != nil {
		return fmt.Errorf("transaction already broadcast; save manifest: %w", err)
	}
	if err := wait(ctx, c.client, tx); err != nil {
		return err
	}
	if err := requireCode(ctx, c.client, addr); err != nil {
		return err
	}
	record.Mined = true
	return save()
}

func wait(ctx context.Context, client *ethclient.Client, tx *types.Transaction) error {
	receipt, err := bind.WaitMined(ctx, client, tx)
	if err != nil {
		return fmt.Errorf("wait for transaction %s (check the manifest before retrying): %w", tx.Hash(), err)
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return fmt.Errorf("transaction %s reverted", tx.Hash())
	}
	return nil
}

func saveManifest(file *os.File, d *deployment) error {
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if _, err := file.Seek(0, 0); err != nil {
		return err
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		return err
	}
	if err := file.Truncate(int64(len(data) + 1)); err != nil {
		return err
	}
	return file.Sync()
}
