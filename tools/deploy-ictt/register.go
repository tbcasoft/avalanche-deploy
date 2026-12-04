package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"time"

	"github.com/ava-labs/libevm/accounts/abi"
	"github.com/ava-labs/libevm/accounts/abi/bind"
	"github.com/ava-labs/libevm/common"
)

type remoteStatus struct {
	Registered       bool
	CollateralNeeded *big.Int
	TokenMultiplier  *big.Int
	MultiplyOnRemote bool
}

func register(ctx context.Context, c config, home, remote *chain, homeArtifact, remoteArtifact contractArtifact, homeRegistry, remoteRegistry common.Address) error {
	file, err := os.OpenFile(c.output, os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("open deployment manifest: %w", err)
	}
	defer file.Close()
	var d deployment
	if err := json.NewDecoder(file).Decode(&d); err != nil {
		return fmt.Errorf("decode deployment manifest: %w", err)
	}
	if d.HomeChainID != "43113" || d.RemoteChainID != fmt.Sprint(c.remoteChainID) ||
		d.HomeBlockchainID != home.blockchain || d.RemoteBlockchainID != remote.blockchain ||
		d.HomeRegistry != homeRegistry || d.RemoteRegistry != remoteRegistry || d.MinVersion != c.version {
		return errors.New("manifest chain IDs, registries, or Teleporter version do not match current flags/endpoints")
	}
	for _, entry := range []struct {
		chain  *chain
		record transaction
	}{{home, d.Token}, {home, d.Home}, {remote, d.Remote}} {
		if !entry.record.Mined || entry.record.Address == (common.Address{}) {
			return errors.New("manifest contains an incomplete deployment; check transaction receipts before proceeding")
		}
		if err := requireCode(ctx, entry.chain.client, entry.record.Address); err != nil {
			return err
		}
	}
	result, err := callContract(ctx, remote.client, d.Remote.Address, remoteArtifact.abi, "getTokenHomeAddress")
	if err != nil {
		return err
	}
	if len(result) != 1 || result[0] != d.Home.Address {
		return errors.New("remote contract's home address does not match manifest")
	}
	result, err = callContract(ctx, remote.client, d.Remote.Address, remoteArtifact.abi, "getTokenHomeBlockchainID")
	if err != nil {
		return err
	}
	if len(result) != 1 || result[0] != [32]byte(home.blockchain) {
		return errors.New("remote contract's home blockchain ID does not match manifest")
	}
	isRegistered := func() (bool, error) {
		result, err := callContract(ctx, home.client, d.Home.Address, homeArtifact.abi,
			"getRemoteTokenTransferrerSettings", [32]byte(remote.blockchain), d.Remote.Address)
		if err != nil {
			return false, err
		}
		if len(result) != 1 {
			return false, errors.New("invalid remote registration settings result")
		}
		status := abi.ConvertType(result[0], new(remoteStatus)).(*remoteStatus)
		return status.Registered, nil
	}
	registered, err := isRegistered()
	if err != nil {
		return err
	}
	if !registered {
		if d.Registration.Hash == (common.Hash{}) {
			contract := bind.NewBoundContract(d.Remote.Address, remoteArtifact.abi, remote.client, remote.client, remote.client)
			tx, err := contract.Transact(remote.auth, "registerWithHome", feeInfo{Amount: new(big.Int)})
			if err != nil {
				return fmt.Errorf("registerWithHome (zero-fee relayer required): %w", err)
			}
			d.Registration = transaction{Address: d.Remote.Address, Hash: tx.Hash()}
			fmt.Printf("Broadcast registration: %s\n", tx.Hash())
			if err := saveManifest(file, &d); err != nil {
				return fmt.Errorf("registration already broadcast; save manifest: %w", err)
			}
			if err := wait(ctx, remote.client, tx); err != nil {
				return err
			}
		} else if !d.Registration.Mined {
			tx, _, err := remote.client.TransactionByHash(ctx, d.Registration.Hash)
			if err != nil {
				return fmt.Errorf("look up prior registration transaction %s: %w", d.Registration.Hash, err)
			}
			if err := wait(ctx, remote.client, tx); err != nil {
				return err
			}
		}
		d.Registration.Mined = true
		if err := saveManifest(file, &d); err != nil {
			return err
		}
		fmt.Println("Waiting for the relayer to deliver registration to Fuji C-Chain...")
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for !registered {
			select {
			case <-ctx.Done():
				return fmt.Errorf("registration delivery not confirmed; verify the relayer and rerun --register-only: %w", ctx.Err())
			case <-ticker.C:
				registered, err = isRegistered()
				if err != nil {
					return fmt.Errorf("read home registration state: %w", err)
				}
			}
		}
	}
	d.Registered = true
	if err := saveManifest(file, &d); err != nil {
		return err
	}
	fmt.Println("Remote registration verified on Fuji C-Chain. No tokens have been bridged.")
	return nil
}
