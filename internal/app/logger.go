package app

import (
	"go.uber.org/fx"
	"go.uber.org/zap"
)

func NewLogger() (*zap.Logger, error) {
	return zap.NewProduction()
}

var LoggerModule = fx.Module("logger",
	fx.Provide(NewLogger),
)
