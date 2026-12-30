# Deploy an ERC-20 interchain token

For token creation and wallet-to-wallet transfers **entirely on your L1**, use
the [same-L1 Go demo](cmd/l1-token-demo/README.md) instead. It requires no
cross-chain infrastructure.

This tool deploys a fixed-supply, 18-decimal ERC-20 and an `ERC20TokenHome`
on Fuji C-Chain, then an `ERC20TokenRemote` on an Avalanche L1. It submits
`registerWithHome` on the L1 and waits until registration is visible on Fuji.
The ICM contracts and generated Go bindings are pinned to
[icm-contracts v1.0.9](https://github.com/ava-labs/icm-contracts/tree/v1.0.9).
The contracts are non-upgradeable. This is deployment tooling, not an audit or
a recommendation to use the contracts for production funds.

## Prerequisites

- Go 1.25.10 or later, RPC access to Fuji and your L1, and gas funds for each
  deployer. The L1 must be an Avalanche EVM chain with the Warp precompile
  enabled, connected to the same Fuji network.
- A deployed, initialized TeleporterRegistry and TeleporterMessenger on each
  chain. Each registry's latest messenger must be the same address, have code
  on its chain, and be usable by both chains. Deploying these ICM components
  is outside this tool's scope. See the upstream
  [registry documentation](https://github.com/ava-labs/icm-contracts/tree/v1.0.9/contracts/teleporter/registry).
- A running, funded ICM relayer configured to relay **Teleporter** messages in
  both directions, including zero-fee messages. Registration uses a zero
  Teleporter fee, so the relayer bears the delivery gas cost. The repository's
  default relayer configuration is `off-chain-registry` only; it does **not**
  relay these messages. Configure each source blockchain with a `teleporter`
  message-contract entry keyed by its messenger address and a `reward-address`
  according to the [relayer configuration reference](https://github.com/ava-labs/icm-services/blob/main/relayer/README.md#message-protocols).
  The current Ansible template does not pass Teleporter settings through on
  both sources, so use a separately configured relayer for this flow.
- The L1's Avalanche blockchain ID (CB58, `CHAIN_ID` in `l1.env`) and EVM
  chain ID (decimal, from its genesis). These are different identifiers.
- Two nonzero Teleporter manager addresses: these own the respective contract's
  Teleporter version and pause controls. Choose trusted addresses or multisigs.
  The recipient receives the entire initial supply on Fuji.

## Run

From this directory, set keys without putting them in shell history or passing
them as command-line arguments. Use dedicated, funded deployer accounts.

```bash
echo "The following private keys are used to sign transaction on the Fuji and L1 networks.  Your EVM wallet can be used for both as long as it has enough funds."
export FUJI_PRIVATE_KEY="0x..."
export L1_PRIVATE_KEY="0x..."

go run . \
  --l1-rpc "https://YOUR_L1_RPC/ext/bc/YOUR_BLOCKCHAIN_ID/rpc" \
  --l1-chain-id "99999" \
  --l1-blockchain-id "YOUR_L1_BLOCKCHAIN_ID" \
  --home-registry "0xFuji TeleporterRegistry address" \
  --remote-registry "0xYOUR_L1_REGISTRY" \
  --home-manager "0xYOUR_FUJI_MANAGER" \
  --remote-manager "0xYOUR_L1_MANAGER" \
  --recipient "0xYOUR_TOKEN_RECIPIENT" \
  --name "Example Token" \
  --symbol "EXAMPLE" \
  --supply "1000000000000000000000000" | tee deployment.jsonl

unset FUJI_PRIVATE_KEY L1_PRIVATE_KEY
```

Replace **all** placeholders. The example supply is 1,000,000 tokens in base
units. Keys are used locally to sign transactions, but environment variables
can be exposed to privileged processes on a shared host. Use trusted RPC
endpoints and TLS where appropriate. The tool checks the EVM and Warp blockchain IDs, registry code
and latest messenger code before sending any transactions. It records each
submitted address and transaction hash as JSON lines immediately, checks every
receipt, then waits up to `--relay-timeout` (default 10 minutes) for the home
to report the remote as registered. A `registration_complete` line is the
success signal. The token exists on Fuji initially; the remote representation
is minted only through a subsequent ICTT transfer. Sending tokens requires
approval of the home contract and a separate ICTT transfer transaction.

**Recovery:** The tool does not resume a partial deployment. If it exits or
times out, preserve the JSON lines, check each transaction and contract on the
appropriate chain, and fix the relayer or failed step before proceeding.
Re-running deploys new contracts and can incur additional gas costs. A mined
registration transaction does not itself prove cross-chain delivery; a timed
out registration may still be relayed later. Inspect the home contract's
`getRemoteTokenTransferrerSettings` for the L1 blockchain ID and remote
address before sending another registration message.

## Rebuild the token artifacts

The compiled ABI and Shanghai-compatible bytecode are checked in and embedded
in the Go binary. To reproduce them after changing the Solidity source:

```bash
npm ci
npm run build:token
```

The pinned compiler and OpenZeppelin dependencies are in `package-lock.json`.
