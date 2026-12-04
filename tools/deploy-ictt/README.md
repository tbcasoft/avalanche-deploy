# Deploy an ERC-20 home/remote pair on Fuji

This Go CLI deploys a fixed-supply test ERC-20 and Avalanche's non-proxy
`ERC20TokenHome` to **Fuji C-Chain**, then `ERC20TokenRemote` to a Fuji EVM L1.
The contracts are from **ava-labs/icm-contracts v1.0.9**, not `icm-services`.
`icm-services` provides the relayer/signature aggregator. The P-Chain cannot run
these Solidity contracts.

## Defaults

| Setting | Value |
|---|---|
| Token name / symbol | `vdn test token` / `VDN` |
| Decimals | `18` |
| Initial supply | `100` tokens (`100000000000000000000` base units) |
| Supply recipient | `0x40fDb5771f2457e48CB2Fab57Fb8720A2fEFc011` |
| Home EVM chain ID | `43113` (Fuji C-Chain only) |
| Remote EVM chain ID | `64812` (verified against the RPC) |
| Remote Avalanche blockchain ID | `2hcLrn5S2zRWU56ddAJhzYy5DFopEhKsK3p1JgSWG3pYiyjDYT` |
| Remote RPC | `http://13.58.125.163:9650/ext/bc/2hcLrn5S2zRWU56ddAJhzYy5DFopEhKsK3p1JgSWG3pYiyjDYT/rpc` |

The recipient receives the initial supply **on Fuji C-Chain**, not on the L1.
The remote is itself the L1 ERC-20 and starts with zero supply. Deployment and
registration do not bridge tokens. The test token has no external mint function.
`VDN` is a default symbol and can be overridden with `--symbol`.

## Prerequisites

- Go 1.25.10+, Git, and Foundry (`forge`; `cast` is useful for inspecting chains).
- A local EVM signing key funded with Fuji AVAX on C-Chain and native gas tokens
  on the L1. The deployer and supply recipient can be different accounts.
- Reachable RPCs. The default L1 RPC is unencrypted HTTP; prefer a trusted
  network/tunnel or an HTTPS RPC override.
- Warp enabled on the L1, plus compatible **TeleporterMessenger and
  TeleporterRegistry already deployed on both chains**. Supply the actual
  registry address on each chain; this tool does not guess registry addresses
  or deploy the messaging infrastructure.
- For registration and subsequent transfers, a funded relayer configured for
  **both directions** between Fuji C-Chain and this L1. This tool sends a
  **zero-fee registration message**, so the relayer must accept zero-fee
  messages and must not filter out the token contracts.

See the repository's [ICM relayer guide](../../docs/l1/ADD-ONS.md#icm-relayer-cross-chain-messaging).
An Avalanche blockchain ID is a CB58/bytes32 identifier; `64812` is an EVM chain
ID, not an Avalanche blockchain ID. Both are checked independently.

## Build

From the repository root:

```bash
cd tools/deploy-ictt

# Fetch the pinned release and its exact Solidity dependencies.
git clone --branch v1.0.9 --depth 1 --recurse-submodules --shallow-submodules \
  https://github.com/ava-labs/icm-contracts.git lib/icm-contracts
git -C lib/icm-contracts rev-parse HEAD
# Expected: dac65983fb956586aebeadab1c4290d2f87927b4

forge build
go build -o deploy-ictt .
```

The local `TestToken.sol` imports the upstream home and remote so that one
`forge build` produces all three deployment artifacts. Foundry uses Solidity
0.8.25, the Shanghai EVM target, and the upstream optimizer settings.
Upstream source and build outputs are ignored by Git.

## Deploy

Keep the raw hex private key (with or without `0x`) in a protected local file,
outside the repository. Do not put keys in command arguments, chat, logs, or
version control. This tool accepts a raw EVM hex key, not a P-Chain
`PrivateKey-...` string or an encrypted keystore.

Set these variables to **existing registry addresses**, not messenger addresses:

```bash
export HOME_REGISTRY=0x...   # Fuji C-Chain TeleporterRegistry
export REMOTE_REGISTRY=0x... # Your L1 TeleporterRegistry
export DEPLOYER_KEY_FILE="$HOME/.config/avalanche/deployer.key"
chmod 600 "$DEPLOYER_KEY_FILE"

./deploy-ictt \
  --private-key-file "$DEPLOYER_KEY_FILE" \
  --home-registry "$HOME_REGISTRY" \
  --remote-registry "$REMOTE_REGISTRY" \
  --output deployment.json
```

The default settings already include the token details and L1 listed above.
Use `./deploy-ictt --help` for overrides. For example, `--manager 0x...` selects
the account controlling the contracts' Teleporter integration; otherwise the
signer is the manager. This is not a token minting role. ICTT limits supported
decimals to 0-18. Supply is entered as a positive whole-token integer and is
scaled exactly using integer arithmetic, with uint256 overflow checks.

Before any transaction, the CLI loads all artifacts and checks both EVM chain
IDs, the Warp blockchain IDs, and the registered messenger's deployed code.
It then deploys in this order:

1. Fixed-supply test ERC-20 on Fuji C-Chain, minting directly to the recipient.
2. `ERC20TokenHome` on Fuji C-Chain, referencing that token.
3. `ERC20TokenRemote` on the L1, referencing the home contract and Fuji's
   **Warp blockchain ID**, not EVM chain ID `43113`.

Every transaction must have a successful receipt and deployed contract code.
The JSON manifest records addresses and transaction hashes immediately after
broadcast and marks each deployment mined only after confirmation.

## Register the remote

Once the relayer is ready, run:

```bash
./deploy-ictt \
  --private-key-file "$DEPLOYER_KEY_FILE" \
  --home-registry "$HOME_REGISTRY" \
  --remote-registry "$REMOTE_REGISTRY" \
  --output deployment.json \
  --register-only \
  --timeout 15m
```

Repeat any RPC, chain-ID, artifact-path, and version overrides from deployment.
The manifest supplies the deployed token addresses. Token name, supply,
recipient, and manager flags do not change existing contracts.

This calls `registerWithHome` on the L1 remote. A successful L1 transaction
does **not** mean registration has arrived on C-Chain: the CLI polls
`getRemoteTokenTransferrerSettings` on the home contract and reports success
only when `registered` is true there. Check the manifest's `registered` field.

After registration, transferring tokens still requires the holder to approve
the home contract and call its `send` function. This CLI does not grant token
allowances, move the recipient's funds, or perform a transfer.

## Failures and retries

- A new deployment refuses to overwrite an existing manifest. Do not remove
  it and blindly rerun: earlier transactions may already have succeeded.
- Deployment is not atomic across chains and does not automatically resume a
  partially deployed pair. Inspect saved transaction hashes and receipts before
  deciding whether to reuse or redeploy contracts.
- If registration delivery times out, fix the relayer and rerun
  `--register-only` with the same manifest. A saved registration transaction is
  reused rather than submitted again; already-delivered registration is checked
  on-chain without submitting a new transaction.
- A reverted or dropped registration transaction needs explicit operator
  investigation; it is not silently replaced.
- Keep the manifest and run only one writer per manifest at a time. If a
  manifest write fails after broadcast, the printed hash/address are needed
  for manual recovery.

These are testnet tools, not an audited production deployment system.

## Development

```bash
go test ./...
ICTT_ARTIFACTS=out go test ./... # Also validate the real compiled constructor/tuple ABIs
ICTT_ARTIFACTS=out ICTT_ANVIL="$(command -v anvil)" go test ./...
```

The last command starts two loopback-only local EVM nodes. It exercises the real
contract constructors, exact supply/recipient balances, duplicate-deployment
protection, and registration delivery/retry handling with stub messaging
infrastructure. It does not send transactions to Fuji.
