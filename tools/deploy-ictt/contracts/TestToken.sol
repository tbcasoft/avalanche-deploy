// SPDX-License-Identifier: MIT
pragma solidity 0.8.25;

import {ERC20} from "@openzeppelin/contracts@5.0.2/token/ERC20/ERC20.sol";
import {ERC20TokenHome} from "icm-contracts/contracts/ictt/TokenHome/ERC20TokenHome.sol";
import {ERC20TokenRemote} from "icm-contracts/contracts/ictt/TokenRemote/ERC20TokenRemote.sol";

contract TestToken is ERC20 {
    uint8 private immutable _tokenDecimals;

    constructor(string memory name_, string memory symbol_, uint8 decimals_, uint256 initialSupply_, address recipient_)
        ERC20(name_, symbol_)
    {
        _tokenDecimals = decimals_;
        _mint(recipient_, initialSupply_);
    }

    function decimals() public view override returns (uint8) {
        return _tokenDecimals;
    }
}
