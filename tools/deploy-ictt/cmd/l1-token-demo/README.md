# Same-L1 ERC-20 demo (Go)

- Deploy a new fixed-supply ERC-20 **directly on your L1**
- Mint its initial supply to the source wallet.
- Transfer source wallet -> wallet A.
- Then transfer wallet A -> wallet B. 

All three transactions use your L1 RPC. This does not use Fuji C-Chain, ICTT, Teleporter, a relayer, or a token bridge.

It reuses the repository's compiled OpenZeppelin-based `./tools/deploy-ictt/contracts/FixedSupplyToken.sol`
contract (18 decimals); there is no subsequent mint function.

## Requirements

- Your L1 EVM RPC URL and **decimal EVM chain ID**, not its Avalanche
  blockchain ID. The RPC-reported chain ID must match `--chain-id`.
- Three distinct EVM wallets. Source and A must each already hold enough
  **native L1 gas tokens**. ERC-20 tokens cannot pay gas. B only receives
  tokens and needs neither a private key nor gas funds.
- Source and A keys on a trusted local machine. Do not send keys to anyone,
  commit them, or paste them into command-line flags. Environment variables
  may be visible to privileged processes; do not run this on a shared host.
- An L1 supporting Shanghai EVM bytecode and allowing the source to deploy
  contracts and both signing wallets to transact under any configured
  Subnet-EVM allowlists.

## Prerequisites

- The actual transfer happens on the L1, source wallet with enough native L1` to pay for transfer transactions fee.
- The actual transfer happens on the L1, Wallet A with enough native L1` to pay for transfer transactions fee.
- Wallet B.  No fees required as it's only the receiver of the tokens.

## Run

### Three-token flow

Add `--multi-token` to deploy three separate demo ERC-20 contracts named and
symbolized **XSGD**, **JPYSC**, and **KRWSC**. Each contract mints `--supply`
to the same source address derived from `SOURCE_PRIVATE_KEY` (`v.sourceKey`).
Tokens are balances at that address, not values stored inside the private key.

All three deployments finish before any transfers. The command then sends
XSGD source -> A -> B, followed by KRWSC source -> A -> B. JPYSC remains
entirely at source. 

`--supply`, `--to-a`, and `--to-b` apply independently to
each token; `--name` and `--symbol` are ignored in this mode.

read -rsp 'Source private key: ' SOURCE_PRIVATE_KEY; echo
export SOURCE_PRIVATE_KEY
read -rsp 'Wallet A private key: ' WALLET_A_PRIVATE_KEY; echo
export WALLET_A_PRIVATE_KEY
exxport RPC="http://13.58.125.163:9650/ext/bc/2hcLrn5S2zRWU56ddAJhzYy5DFopEhKsK3p1JgSWG3pYiyjDYT/rpc"

```bash
GOTOOLCHAIN=go1.25.10 go run ./cmd/l1-token-demo \
  --multi-token \
  --rpc 'https://YOUR_L1_RPC/ext/bc/YOUR_BLOCKCHAIN_ID/rpc' \
  --chain-id '99999' \
  --wallet-b '0xYOUR_WALLET_B_ADDRESS' \
  --supply '1000000000000000000000' \
  --to-a '100000000000000000000' \
  --to-b '50000000000000000000' > l1-multi-token-demo.jsonl
  
 ubuntu@ip-10-8-3-214:/data/tbcasoft/avalanche-deploy/tools/deploy-ictt/cmd/l1-token-demo$ ./l1-token-demo --multi-token \
--rpc $RPC \
--chain-id '64812' \
--wallet-b '0x458b093AdD4138AE796E95744844a6bEA04F3196' \
--supply '1000000000000000000000' \
--to-a '100000000000000000000' \
--to-b '50000000000000000000' > l1-multi-token-demo.jsonl
```

Final balances are source **900**, A **50**, B **50** for each of XSGD and
KRWSC; JPYSC balances are source **1,000**, A **0**, B **0**. Source pays
gas for three deployments and two transfers; A pays gas for two transfers.
JSON transaction records identify the token address and symbol. Three
`"stage":"token_complete"` records report final balances, followed by one
overall `"stage":"complete"` record only after all balances are verified.
The seven transactions are not atomic; re-running deploys three new contracts
and does not resume earlier work.

### Single-token flow (default)

From `tools/deploy-ictt`, read dedicated test-wallet keys without echoing them
or saving their values in shell history (Bash):

```bash
read -rsp 'Source private key: ' SOURCE_PRIVATE_KEY; echo
export SOURCE_PRIVATE_KEY
read -rsp 'Wallet A private key: ' WALLET_A_PRIVATE_KEY; echo
export WALLET_A_PRIVATE_KEY
exxport RPC="http://13.58.125.163:9650/ext/bc/2hcLrn5S2zRWU56ddAJhzYy5DFopEhKsK3p1JgSWG3pYiyjDYT/rpc"

GOTOOLCHAIN=go1.25.10 go run ./cmd/l1-token-demo \
  --rpc 'https://YOUR_L1_RPC/ext/bc/YOUR_BLOCKCHAIN_ID/rpc' \
  --chain-id '99999' \
  --wallet-b '0xYOUR_WALLET_B_ADDRESS' \
  --name 'Demo Token' \
  --symbol 'DEMO' \
  --supply '1000000000000000000000' \
  --to-a '100000000000000000000' \
  --to-b '50000000000000000000' > l1-token-demo.jsonl

unset SOURCE_PRIVATE_KEY WALLET_A_PRIVATE_KEY

E.g. cmd:

ubuntu@ip-10-8-3-214:/data/tbcasoft/avalanche-deploy/tools/deploy-ictt/cmd/l1-token-demo$ ./l1-token-demo --rpc $RPC \
> --chain-id "64812" \
> --wallet-b "0x458b093AdD4138AE796E95744844a6bEA04F3196" \
> --name "XSGD" \
> --supply 1000000000000000000000 \
> --to-a 100000000000000000000 \
> --to-b 50000000000000000000 > l1-token-demo.jsonl
```

Replace the RPC, chain ID, and B address.

L1-token-demo executes against the L1 endpoint you pass with --rpc—it doesn’t select Fuji or mainnet itself. 
It also rejects Avalanche’s Fuji and mainnet C-Chain IDs (43113 and 43114), so it isn’t intended to transact on either C-Chain.

Source and A addresses are derived
from their private keys. The example creates **1,000 DEMO**, sends **100 DEMO**
to A, then **50 DEMO** from A to B. Final balances: source **900**, A **50**,
B **50**. All amount flags use integer base units: `10^18` units = 1 DEMO.
The required ordering is `supply >= to-a >= to-b > 0`.

The command checks chain identity and positive native balances before sending.
A positive gas balance does not guarantee sufficient funds; transaction
estimation/submission errors are reported and stop the flow. It records
transaction hashes and the token address as JSON lines immediately after each
submission, checks successful receipts, and verifies all three token balances
after deployment and each transfer. Only a final `"stage":"complete"` line
means the entire flow succeeded. `--timeout` defaults to 5 minutes for preflight
and each transaction stage. The tool does not verify the L1's Fuji affiliation:
confirm the endpoint and chain ID yourself.

**Recovery:** The three transactions are not atomic. On failure, earlier
successful steps remain on-chain. A receipt timeout or interrupted RPC call
can leave a transaction pending or mined; inspect the recorded transactions
and wallet history before proceeding. 

**Re-running always deploys a new token**
and repeats the flow, spending more gas; it does not resume a partial run.
Use dedicated idle test wallets: concurrent transactions or token movements
can invalidate nonce selection or exact-balance checks.

To build a standalone binary and run the focused tests:

```bash
GOTOOLCHAIN=go1.25.10 go build -o /tmp/l1-token-demo ./cmd/l1-token-demo
GOTOOLCHAIN=go1.25.10 go test ./cmd/l1-token-demo
```

Solidity sources and reproducible artifact build instructions are in the
[parent tool](../../README.md#rebuild-the-token-artifacts). No Node.js or
Solidity compiler is needed to build or run the Go command.
