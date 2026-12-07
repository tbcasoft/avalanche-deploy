# Avalanche ICTT Go deployer

Two commands:

```bash
go run . deploy
go run . register
```

This deploys an ERC-20 token and `ERC20TokenHomeUpgradeable` on Fuji C-Chain,
then `ERC20TokenRemoteUpgradeable` on the user's Avalanche L1. Registration
is initiated by calling `registerWithHome` on the L1 Remote and verified by
reading the Home's remote settings on Fuji.

Core Components of ICM Messenger

- TeleporterMessenger:  the main smart contract deployed on chains to send and receive cross-chain messages.  The smart contract that implements ICM (interchain message).
- TeleporterRegistry: A contract that tracks different versions of the TeleporterMessenger interface.
- AWM (Avalanche Warp Messaging): The underlying low-level virtual machine signing and verification layer. 
- ICM Relayers: Off-chain services that listen for source events, aggregate BLS signatures, and submit them to destination chains.

`L1_TELEPORTER_REGISTRY` is intentionally a required placeholder. Set it to
the actual, non-zero TeleporterRegistry address deployed on your L1 before
running `deploy`. The zero placeholder is rejected.

```bash
export L1_TELEPORTER_REGISTRY=0xYOUR_REAL_L1_TELEPORTER_REGISTRY
```

There is a canonical address for TeleporterRegistry on the Fuji C-chain, it's:
`0xF86Cb19Ad8405AEFa7d09C778215D2Cb6eBfB228`.

## Environment

```bash
export PRIVATE_KEY=0x...
export FUJI_RPC="Use your rpc node that is synced with P and C chains."
NOTE:  the defult fuji rpc is https://api.avax-test.network/ext/bc/C/rpc
 
export L1_RPC=https://YOUR-L1-RPC
NOTE:  e.g. L1_RPC="http://13.58.125.163:9650/ext/bc/2hcLrn5S2zRWU56ddAJhzYy5DFopEhKsK3p1JgSWG3pYiyjDYT/rpc"

export L1_TELEPORTER_REGISTRY=0xYOUR_REAL_L1_TELEPORTER_REGISTRY
export TOKEN_NAME="vdn test token"
export TOKEN_SYMBOL=vdntoken
```

Optional:
- `FUJI_INFO_RPC`: defaults to the Fuji RPC host plus `/ext/info`.
- `TOKEN_ARTIFACT`, `HOME_ARTIFACT` (address of deployed TokenHome contract), `REMOTE_ARTIFACT` (address of deployed TokenRemote contract): override artifact paths.

The L1 Blockchain ID is configured from the user's CB58 value in `main.go`.
Fuji's Blockchain ID is queried from `info.getBlockchainID` on the C-chain.

## Build Solidity artifacts

Clone the official repo and build the ICTT contracts:

```bash
git clone https://github.com/ava-labs/icm-services.git
cd icm-services
git submodule update --init --recursive
forge build --root icm-contracts
NOTE: build it from icm-services, not icm-contracts. icm-contracts is not the Foundry project root. The repository foundry.toml is at the repository root and points to icm-contracts/avalanche/.
```

The exact output layout can vary by Foundry/repository version. Locate the
three JSON artifacts:

```bash
find out -name 'ERC20TokenHomeUpgradeable.json'
Note:  find command returns out/ERC20TokenHomeUpgradeable.sol/ERC20TokenHomeUpgradeable.json
find out -name 'ERC20TokenRemoteUpgradeable.json'
```

Copy them into this project's `artifacts/` directory, renaming to:

```text
artifacts/ERC20TokenHomeUpgradeable.json
artifacts/ERC20TokenRemoteUpgradeable.json
```

Build the demo ERC-20 token artifact using Foundry 1.x and solc 0.8.30:

```bash
mkdir demo-token && cd demo-token
forge init --no-git
# Copy ../token/DemoERC20.sol into src/DemoERC20.sol
forge build
cp out/DemoERC20.sol/DemoERC20.json ../artifacts/DemoERC20.json
cd ..
```

If your `icm-services` checkout uses a different Foundry root, use `find`
to locate the artifact JSON files and copy them. Do not mix artifacts from
different ICM contract releases. The Go ABI tuple types must match the
artifacts being used.

## Go dependencies

```bash
go mod init avalanche-ictt-go
go get github.com/ethereum/go-ethereum
go mod tidy
```

## Execute

```bash
go run . deploy
```

Review `deployment.json`, then:

```bash
go run . register
```

`deploy` refuses to run if `deployment.json` already exists, to reduce the
risk of accidentally deploying duplicate contracts. Back up/remove the file
only when intentionally starting a fresh deployment.

## Security and operational notes

- Use a dedicated test wallet and keep private keys out of source control.
- The same key is used on both chains and must have native gas funds on Fuji
  and your L1.
- The L1 registry placeholder must be replaced with the actual registry.
- The L1 must have a compatible Teleporter Messenger/Registry and a working
  relayer path from L1 to Fuji.
- The registration message is asynchronous. A successful L1 transaction
  is not proof that Fuji accepted it; the `register` command polls the Fuji
  Home contract.
- This sample token is a minimal demonstration ERC-20, not an audited
  production token.
- The code uses a zero Teleporter fee incentive. This does not pay the
  relayer; the relayer operator must be configured and funded separately.
- Before production use, pin the `icm-services` release/commit, compile with
  that release's toolchain, and verify the ABI/constructor definitions.
