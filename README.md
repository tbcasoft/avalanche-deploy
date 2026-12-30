# **L1 Wallet Transfer Demo**

Demo of 3 difference erc-20 tokens from:

Source (owner) wallet → Issuer Institutional Wallet (SimplyGo) → Acquirer Institutional Wallet  (PayPay)

Notes:
- An end user wallet is not involved in this flow.
- Steps beyond acquirer receiving the tokens will be Hivex backend business process (e.g. current settlement process)

## Repo Layout
```text
tools/deploy-ictt/  Runtime config and genesis files (L1 + Primary Network)
```
| | **Title Placeholder** | **Title Placeholder** |
|---|---|---|
| **Guide** | [Demo](tools/deploy-ictt/cmd/l1-token-demo/README.md) |

# Avalanche Deploy

Production infrastructure automation for Avalanche blockchains.

## Two Paths

| | **Path 1:  Using Avalanche Provided Terraform Scripts** | **Path 2:  execute the stand-alone Golang binary for each step.** |
|---|---|---|
| **What** | Using out-of-box Terraform artifact for your deployment. | Exeucte stand-alone Golang binary built by TBCA for each step of the deployment. |
| **Features** | Validators, archive + pruned RPC, eRPC load balancer (built-in), monitoring, block explorer, faucet, The Graph, ICM Relayer, Safe | Create subnet, chain, convert to subnet to L1, and deploy appropriate smart contracts.|
| **Guide** | [L1 Deployment](docs/l1/DEPLOYMENT.md) | [Create subnet](tools/create-subnet/README.md) <br/>[Create Chain](tools/create-chain/README.md) <br/>[Convert Subnet to L1](tools/convert-subnet-to-l1/README.md) <br/>[ValidatorManager Smart Contract Deployment](tools/initialize-validator-manager/README.md)|


### The following is the out-of-box documentation for "path 1".**

| | **Launch an Avalanche L1** | **Run Primary Network Validators** |
|---|---|---|
| **What** | Deploy your own L1 blockchain with validators, RPC nodes, and a full service stack | Operate production Avalanche Primary Network validators |
| **Features** | Validators, archive + pruned RPC, eRPC load balancer (built-in), monitoring, block explorer, faucet, The Graph, ICM Relayer, Safe | Validators, staking key backup, database snapshots, near-zero-downtime migration, monitoring |
| **Clouds** | AWS, GCP, Azure | AWS |
| **Guide** | [L1 Deployment](docs/l1/DEPLOYMENT.md) | [Primary Network](docs/primary-network/DEPLOYMENT.md) |

Both paths support deployment via **Terraform + Ansible** (cloud VMs) or **[Kubernetes](kubernetes/README.md)** (existing clusters).

## Prerequisites

Install Terraform, Ansible, AWS CLI, Go, jq, and shellcheck — or run `make setup`.

## Getting Started

1. **L1 blockchain** — follow the [L1 Deployment Guide](docs/l1/DEPLOYMENT.md)
2. **Primary Network validators** — follow the [Primary Network Guide](docs/primary-network/DEPLOYMENT.md)

## Repo Layout

```text
configs/      Runtime config and genesis files (L1 + Primary Network)
terraform/    Provider infrastructure roots (l1/ and primary-network/)
ansible/      Deployment and operations playbooks/roles
scripts/      Operator helper scripts (l1/ and primary-network/)
tools/        Go CLIs (create-l1, initialize-validator-manager)
tests/        E2E and dry-run tests
kubernetes/   Kubernetes deployment path (Helm-based)
docs/         Guides and reference docs
```

## Documentation

- [Same-L1 ERC-20 demo](tools/deploy-ictt/cmd/l1-token-demo/README.md) — Go command to create a token, mint to source, then transfer source -> A -> B
- [L1 Deployment](docs/l1/DEPLOYMENT.md) — Full L1 runbook
- [Primary Network](docs/primary-network/DEPLOYMENT.md) — Validator deployment, snapshots, migration
- [Add-ons](docs/l1/ADD-ONS.md) — Blockscout, faucet, eRPC, The Graph, ICM Relayer, Safe
- [Operations](docs/OPERATIONS.md) — Upgrades, health checks, monitoring, rolling restarts
- [Troubleshooting](docs/TROUBLESHOOTING.md) — Common issues and fixes
- [Kubernetes](kubernetes/README.md) — Helm-based deployment alternative
- [Security](SECURITY.md) — Security expectations and guidelines

## Command Help

```bash
make help          # Overview
make help-l1       # L1 commands
make help-primary  # Primary Network commands
make k8s-help      # Kubernetes commands
make help-all      # Everything
```
