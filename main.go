package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

const (
	fujiRPCDefault = "https://api.avax-test.network/ext/bc/C/rpc"
	fujiRegistry   = "0xF86Cb19Ad8405AEFa7d09C778215D2Cb6eBfB228"

	// Avalanche CB58 Blockchain ID supplied by the user:
	l1BlockchainIDCB58 = "2hcLrn5S2zRWU56ddAJhzYy5DFopEhKsK3p1JgSWG3pYiyjDYT"

	// Replace this with the actual TeleporterRegistry address deployed on your L1.
	// A zero/placeholder value is deliberately rejected before deployment.
	l1RegistryPlaceholder = "0x0000000000000000000000000000000000000000"

	deploymentFile       = "deployment.json"
	tokenDecimals        = uint8(18)
	minTeleporterVersion = uint64(1)
)

type ArtifactFile struct {
	ABI      json.RawMessage `json:"abi"`
	Bytecode struct {
		Object string `json:"object"`
	} `json:"bytecode"`
}

type Artifact struct {
	ABI      abi.ABI
	Bytecode []byte
}

type Chain struct {
	Client  *ethclient.Client
	Auth    *bind.TransactOpts
	ChainID *big.Int
}

type Deployment struct {
	FujiEVMChainID   string `json:"fujiEvmChainId"`
	L1EVMChainID     string `json:"l1EvmChainId"`
	FujiBlockchainID string `json:"fujiBlockchainIdHex"`
	L1BlockchainID   string `json:"l1BlockchainIdHex"`
	Deployer         string `json:"deployer"`
	TokenAddress     string `json:"tokenAddress"`
	HomeAddress      string `json:"homeAddress"`
	RemoteAddress    string `json:"remoteAddress"`
	TokenName        string `json:"tokenName"`
	TokenSymbol      string `json:"tokenSymbol"`
	CreatedAt        string `json:"createdAt"`
}

type RemoteSettings struct {
	TeleporterRegistryAddress common.Address `abi:"teleporterRegistryAddress"`
	TeleporterManager         common.Address `abi:"teleporterManager"`
	MinTeleporterVersion      *big.Int       `abi:"minTeleporterVersion"`
	TokenHomeBlockchainID     [32]byte       `abi:"tokenHomeBlockchainID"`
	TokenHomeAddress          common.Address `abi:"tokenHomeAddress"`
	TokenHomeDecimals         uint8          `abi:"tokenHomeDecimals"`
}

type TeleporterFeeInfo struct {
	FeeTokenAddress common.Address `abi:"feeTokenAddress"`
	Amount          *big.Int       `abi:"amount"`
}

func requiredEnv(k string) string {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		fatalf("missing environment variable %s", k)
	}
	return v
}

func artifactPath(envName, fallback string) string {
	if p := strings.TrimSpace(os.Getenv(envName)); p != "" {
		return p
	}
	return fallback
}

func loadArtifact(path string) (*Artifact, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read artifact %s: %w", path, err)
	}
	var f ArtifactFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("decode artifact %s: %w", path, err)
	}
	parsed, err := abi.JSON(strings.NewReader(string(f.ABI)))
	if err != nil {
		return nil, fmt.Errorf("parse ABI %s: %w", path, err)
	}
	bytecode := common.FromHex(strings.TrimPrefix(f.Bytecode.Object, "0x"))
	if len(bytecode) == 0 {
		return nil, fmt.Errorf("artifact %s has empty bytecode", path)
	}
	return &Artifact{ABI: parsed, Bytecode: bytecode}, nil
}

// connect uses your wallet private as a transaction signer for requests to the requested rpc node.
//
// Returns a connection handle to the rpc node.
//
// Args:
//
//	rpc is the Fuji or your L1 rpc endpoint.
//	privateKey is from your wallet and will be used as a transaction signer for requests to the rpc node.
func connect(ctx context.Context, rpc, privateKey string) (*Chain, error) {
	client, err := ethclient.DialContext(ctx, rpc)
	if err != nil {
		return nil, fmt.Errorf("connect %s: %w", rpc, err)
	}
	key, err := crypto.HexToECDSA(strings.TrimPrefix(privateKey, "0x"))
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("parse PRIVATE_KEY: %w", err)
	}
	chainID, err := client.ChainID(ctx)
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("read EVM chain ID: %w", err)
	}
	auth, err := bind.NewKeyedTransactorWithChainID(key, chainID)
	if err != nil {
		client.Close()
		return nil, err
	}
	auth.Context = ctx
	return &Chain{Client: client, Auth: auth, ChainID: chainID}, nil
}

func waitMined(ctx context.Context, c *Chain, tx *types.Transaction) (*types.Receipt, error) {
	fmt.Printf("submitted tx: %s\n", tx.Hash().Hex())
	receipt, err := bind.WaitMined(ctx, c.Client, tx)
	if err != nil {
		return nil, fmt.Errorf("wait for %s: %w", tx.Hash(), err)
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return receipt, fmt.Errorf("transaction reverted: %s", tx.Hash())
	}
	fmt.Printf("confirmed tx: %s (block %s)\n", tx.Hash(), receipt.BlockNumber)
	return receipt, nil
}

func deployContract(ctx context.Context, c *Chain, a *Artifact, args ...interface{}) (common.Address, error) {
	auth := *c.Auth
	addr, tx, _, err := bind.DeployContract(&auth, a.ABI, a.Bytecode, c.Client, args...)
	if err != nil {
		return common.Address{}, fmt.Errorf("deploy contract: %w", err)
	}
	if _, err := waitMined(ctx, c, tx); err != nil {
		return common.Address{}, err
	}
	fmt.Printf("deployed: %s\n", addr.Hex())
	return addr, nil
}

func transact(ctx context.Context, c *Chain, a *Artifact, addr common.Address, method string, args ...interface{}) error {
	contract := bind.NewBoundContract(addr, a.ABI, c.Client, c.Client, c.Client)
	auth := *c.Auth
	tx, err := contract.Transact(&auth, method, args...)
	if err != nil {
		return fmt.Errorf("%s: submit transaction: %w", method, err)
	}
	_, err = waitMined(ctx, c, tx)
	return err
}

func call(ctx context.Context, c *Chain, a *Artifact, addr common.Address, method string, args ...interface{}) ([]interface{}, error) {
	contract := bind.NewBoundContract(addr, a.ABI, c.Client, c.Client, c.Client)
	var out []interface{}
	err := contract.Call(&bind.CallOpts{Context: ctx}, &out, method, args...)
	return out, err
}

// CB58 is Base58(data || last4(SHA256(data))). Avalanche Blockchain IDs
// are 32-byte data values encoded this way.
func decodeCB58(s string) ([32]byte, error) {
	var out [32]byte
	const alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	n := new(big.Int)
	base := big.NewInt(58)
	for _, r := range s {
		i := strings.IndexRune(alphabet, r)
		if i < 0 {
			return out, fmt.Errorf("invalid CB58 character %q", r)
		}
		n.Mul(n, base)
		n.Add(n, big.NewInt(int64(i)))
	}
	raw := n.Bytes()
	leading := 0
	for leading < len(s) && s[leading] == '1' {
		leading++
	}
	raw = append(make([]byte, leading), raw...)
	if len(raw) != 36 {
		return out, fmt.Errorf("CB58 value decoded to %d bytes; expected 36", len(raw))
	}
	payload, checksum := raw[:32], raw[32:]
	sum := sha256.Sum256(payload)
	if !bytes.Equal(checksum, sum[28:]) {
		return out, errors.New("CB58 checksum mismatch")
	}
	copy(out[:], payload)
	return out, nil
}

func bytes32Hex(b [32]byte) string { return "0x" + common.Bytes2Hex(b[:]) }

type infoResponse struct {
	Result struct {
		BlockchainID string `json:"blockchainID"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func getFujiBlockchainID(ctx context.Context, infoURL string) ([32]byte, error) {
	var zero [32]byte
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"info.getBlockchainID","params":{"alias":"C"}}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, infoURL, bytes.NewReader(body))
	if err != nil {
		return zero, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return zero, fmt.Errorf("call Fuji info API %s: %w", infoURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return zero, fmt.Errorf("Fuji info API HTTP %s: %s", resp.Status, string(b))
	}
	var result infoResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return zero, err
	}
	if result.Error != nil {
		return zero, fmt.Errorf("info.getBlockchainID: %s", result.Error.Message)
	}
	if result.Result.BlockchainID == "" {
		return zero, errors.New("info.getBlockchainID returned empty blockchainID")
	}
	return decodeCB58(result.Result.BlockchainID)
}

func defaultFujiInfoURL(fujiRPC string) string {
	const suffix = "/ext/bc/C/rpc"
	if strings.HasSuffix(fujiRPC, suffix) {
		return strings.TrimSuffix(fujiRPC, suffix) + "/ext/info"
	}
	if strings.HasSuffix(fujiRPC, "/") {
		return strings.TrimSuffix(fujiRPC, "/") + "/ext/info"
	}
	return fujiRPC + "/ext/info"
}

func saveDeployment(d Deployment) error {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	tmp := deploymentFile + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, deploymentFile)
}

func loadDeployment() (Deployment, error) {
	var d Deployment
	b, err := os.ReadFile(deploymentFile)
	if err != nil {
		return d, fmt.Errorf("read %s: %w (run `deploy` first)", deploymentFile, err)
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return d, err
	}
	return d, nil
}

func runDeploy(ctx context.Context) error {
	if _, err := os.Stat(deploymentFile); err == nil {
		return fmt.Errorf("%s already exists; refusing to redeploy. Back it up/remove it only if you intend a fresh deployment", deploymentFile)
	}

	privateKey := requiredEnv("PRIVATE_KEY")
	fujiRPC := os.Getenv("FUJI_RPC")
	if fujiRPC == "" {
		fujiRPC = fujiRPCDefault
	}
	l1RPC := requiredEnv("L1_RPC")

	l1RegistryText := os.Getenv("L1_TELEPORTER_REGISTRY")
	if l1RegistryText == "" {
		l1RegistryText = l1RegistryPlaceholder
	}
	if !common.IsHexAddress(l1RegistryText) || common.HexToAddress(l1RegistryText) == (common.Address{}) {
		return fmt.Errorf("set L1_TELEPORTER_REGISTRY to the real non-zero TeleporterRegistry address on your L1; placeholder currently is %s", l1RegistryText)
	}
	l1Registry := common.HexToAddress(l1RegistryText)

	//Artifact in this context is the Foundry compile bytecode of the smart contract.
	fujiTokenArtifact, err := loadArtifact(artifactPath("TOKEN_ARTIFACT", "artifacts/DemoERC20.json"))
	if err != nil {
		return err
	}
	//On build machine, artifact located at /data/tbcasoft/icm-services/out/ERC20TokenHomeUpgradeable.sol/ERC20TokenHomeUpgradeable.json
	homeArtifact, err := loadArtifact(artifactPath("HOME_ARTIFACT", "artifacts/ERC20TokenHomeUpgradeable.json"))
	if err != nil {
		return err
	}
	remoteArtifact, err := loadArtifact(artifactPath("REMOTE_ARTIFACT", "artifacts/ERC20TokenRemoteUpgradeable.json"))
	if err != nil {
		return err
	}

	fuji, err := connect(ctx, fujiRPC, privateKey)
	if err != nil {
		return err
	}
	defer fuji.Client.Close()
	if fuji.ChainID.Cmp(big.NewInt(43113)) != 0 {
		return fmt.Errorf("FUJI_RPC returned EVM chain ID %s, expected Fuji 43113", fuji.ChainID)
	}

	l1, err := connect(ctx, l1RPC, privateKey)
	if err != nil {
		return err
	}
	defer l1.Client.Close()
	if fuji.Auth.From != l1.Auth.From {
		return errors.New("deployer address mismatch")
	}

	fujiInfoURL := os.Getenv("FUJI_INFO_RPC")
	if fujiInfoURL == "" {
		fujiInfoURL = defaultFujiInfoURL(fujiRPC)
	}
	fujiBlockchainID, err := getFujiBlockchainID(ctx, fujiInfoURL)
	if err != nil {
		return err
	}

	l1BlockchainID, err := decodeCB58(l1BlockchainIDCB58)
	if err != nil {
		return fmt.Errorf("decode configured L1 Blockchain ID: %w", err)
	}

	tokenName := os.Getenv("TOKEN_NAME")
	if tokenName == "" {
		tokenName = "Example ICTT Token"
	}
	tokenSymbol := os.Getenv("TOKEN_SYMBOL")
	if tokenSymbol == "" {
		tokenSymbol = "EICTT"
	}

	// The initial supply is 1,000,000 tokens at 18 decimals.
	supply := new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)
	supply.Mul(supply, big.NewInt(1_000_000))

	fmt.Println("Deployer:", fuji.Auth.From.Hex())
	fmt.Println("Fuji EVM chain ID:", fuji.ChainID)
	fmt.Println("L1 EVM chain ID:", l1.ChainID)
	fmt.Println("Fuji Blockchain ID:", bytes32Hex(fujiBlockchainID))
	fmt.Println("L1 Blockchain ID:", bytes32Hex(l1BlockchainID))

	// 1. Deploy the underlying ERC-20 on Fuji.  The demo tokens are minted to the deployer wallet passed in fuji.Auth.From
	token, err := deployContract(ctx, fuji, fujiTokenArtifact, tokenName, tokenSymbol, supply, fuji.Auth.From)
	if err != nil {
		return err
	}

	// 2. Deploy and initialize ERC20TokenHomeUpgradeable on Fuji.
	// Current constructor takes ICMInitializable; enum value 0 is the
	// deployable/initializable implementation mode used by Avalanche examples.
	home, err := deployContract(ctx, fuji, homeArtifact, big.NewInt(0))
	if err != nil {
		return err
	}
	if err := transact(ctx, fuji, homeArtifact, home, "initialize",
		common.HexToAddress(fujiRegistry),
		fuji.Auth.From,
		new(big.Int).SetUint64(minTeleporterVersion),
		token,
		tokenDecimals,
	); err != nil {
		return fmt.Errorf("initialize TokenHome: %w", err)
	}

	// 3. Deploy and initialize ERC20TokenRemoteUpgradeable on the L1.
	remote, err := deployContract(ctx, l1, remoteArtifact, big.NewInt(0))
	if err != nil {
		return err
	}

	settings := RemoteSettings{
		TeleporterRegistryAddress: l1Registry,
		TeleporterManager:         fuji.Auth.From,
		MinTeleporterVersion:      new(big.Int).SetUint64(minTeleporterVersion),
		TokenHomeBlockchainID:     fujiBlockchainID,
		TokenHomeAddress:          home,
		TokenHomeDecimals:         tokenDecimals,
	}
	if err := transact(ctx, l1, remoteArtifact, remote, "initialize",
		settings, tokenName, tokenSymbol, tokenDecimals,
	); err != nil {
		return fmt.Errorf("initialize TokenRemote: %w", err)
	}

	d := Deployment{
		FujiEVMChainID:   fuji.ChainID.String(),
		L1EVMChainID:     l1.ChainID.String(),
		FujiBlockchainID: bytes32Hex(fujiBlockchainID),
		L1BlockchainID:   bytes32Hex(l1BlockchainID),
		Deployer:         fuji.Auth.From.Hex(),
		TokenAddress:     token.Hex(),
		HomeAddress:      home.Hex(),
		RemoteAddress:    remote.Hex(),
		TokenName:        tokenName,
		TokenSymbol:      tokenSymbol,
		CreatedAt:        time.Now().UTC().Format(time.RFC3339),
	}
	if err := saveDeployment(d); err != nil {
		return fmt.Errorf("save deployment addresses: %w", err)
	}

	fmt.Println("\nDeployment complete. Addresses saved to", deploymentFile)
	fmt.Println("Fuji ERC20:", d.TokenAddress)
	fmt.Println("Fuji Home:", d.HomeAddress)
	fmt.Println("L1 Remote:", d.RemoteAddress)
	fmt.Println("Next: go run . register")
	return nil
}

func runRegister(ctx context.Context) error {
	d, err := loadDeployment()
	if err != nil {
		return err
	}

	privateKey := requiredEnv("PRIVATE_KEY")
	fujiRPC := os.Getenv("FUJI_RPC")
	if fujiRPC == "" {
		fujiRPC = fujiRPCDefault
	}
	l1RPC := requiredEnv("L1_RPC")

	fuji, err := connect(ctx, fujiRPC, privateKey)
	if err != nil {
		return err
	}
	defer fuji.Client.Close()
	l1, err := connect(ctx, l1RPC, privateKey)
	if err != nil {
		return err
	}
	defer l1.Client.Close()

	if fuji.ChainID.String() != d.FujiEVMChainID {
		return fmt.Errorf("Fuji RPC chain ID changed: deployment=%s current=%s", d.FujiEVMChainID, fuji.ChainID)
	}
	if l1.ChainID.String() != d.L1EVMChainID {
		return fmt.Errorf("L1 RPC chain ID changed: deployment=%s current=%s", d.L1EVMChainID, l1.ChainID)
	}

	remoteArtifact, err := loadArtifact(artifactPath("REMOTE_ARTIFACT", "artifacts/ERC20TokenRemoteUpgradeable.json"))
	if err != nil {
		return err
	}
	homeArtifact, err := loadArtifact(artifactPath("HOME_ARTIFACT", "artifacts/ERC20TokenHomeUpgradeable.json"))
	if err != nil {
		return err
	}

	remote := common.HexToAddress(d.RemoteAddress)
	home := common.HexToAddress(d.HomeAddress)
	l1ID, err := decodeCB58(l1BlockchainIDCB58)
	if err != nil {
		return err
	}

	// TeleporterFeeInfo is (feeTokenAddress, amount). No incentive fee:
	// zero address and zero amount. The relayer still needs to be funded
	// operationally by its operator.
	fee := TeleporterFeeInfo{FeeTokenAddress: common.Address{}, Amount: big.NewInt(0)}
	if err := transact(ctx, l1, remoteArtifact, remote, "registerWithHome", fee); err != nil {
		return fmt.Errorf("registerWithHome on L1: %w", err)
	}
	fmt.Println("registerWithHome transaction confirmed on L1.")

	// Registration is asynchronous. Verify Home's mapping on Fuji.
	homeContract := bind.NewBoundContract(home, homeArtifact.ABI, fuji.Client, fuji.Client, fuji.Client)
	deadline := time.NewTimer(20 * time.Minute)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		var out []interface{}
		err := homeContract.Call(
			&bind.CallOpts{Context: ctx},
			&out,
			"getRemoteTokenTransferrerSettings",
			l1ID,
			remote,
		)
		if err == nil && len(out) == 4 {
			registered, ok := out[0].(bool)
			if ok && registered {
				fmt.Println("\nSUCCESS: Fuji TokenHome confirms the L1 TokenRemote is registered.")
				fmt.Printf("Home: %s\nRemote: %s\nL1 Blockchain ID: %s\n", home.Hex(), remote.Hex(), bytes32Hex(l1ID))
				fmt.Println("Registration settings:", out)
				return nil
			}
		} else if err != nil {
			fmt.Println("Waiting for registration delivery; Home query:", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("timed out waiting for Fuji Home registration; inspect relayer and Teleporter delivery")
		case <-ticker.C:
			fmt.Println("Remote not registered on Fuji yet; waiting for ICM relayer...")
		}
	}
}

func fatalf(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "deploy" && os.Args[1] != "register") {
		fmt.Fprintln(os.Stderr, "usage: go run . {deploy|register}")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	var err error
	switch os.Args[1] {
	case "deploy":
		err = runDeploy(ctx)
	case "register":
		err = runRegister(ctx)
	}
	if err != nil {
		fatalf("ERROR: %v", err)
	}
}

// Keep filepath imported in this starter project so artifact paths can
// conveniently be made relative by downstream extensions.
var _ = filepath.Clean
