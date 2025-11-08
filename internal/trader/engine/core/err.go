package core

import (
	"errors"
)

var (
	ErrOrderId       = errors.New("order id error")
	ErrOrderSide     = errors.New("order side error (buy/sell)")
	ErrOrderType     = errors.New("order type error (Limit/Market)")
	ErrPriceTooLow   = errors.New("price is too low")
	ErrPriceTooHigh  = errors.New("price is too high")
	ErrPriceDecimal  = errors.New("price decimal places exceeds limit")
	ErrAmount        = errors.New("amount is too low or invalid")
	ErrAmountDecimal = errors.New("amount decimal places exceeds limit")
	ErrTotal         = errors.New("total is too low or invalid")
)
