// work-appeal-disposition consumes one administrator authorization using the
// private creation capability. It prepares a repair without supplier calls.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	billingstore "dianying.local/backend/internal/billing/store"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identityruntime"
)

func run(ctx context.Context, workspace, authorization string) (application.WorkAppealRepairReceipt, error) {
	if workspace == "" || authorization == "" {
		return application.WorkAppealRepairReceipt{}, errors.New("workspace and authorization are required")
	}
	runtime, closeIdentity, err := identityruntime.OpenFromEnv(ctx)
	if err != nil || runtime == nil {
		return application.WorkAppealRepairReceipt{}, errors.New("authorized execution database unavailable")
	}
	defer closeIdentity()
	txs, auth := runtime.Transactions, runtime.Identity
	refs := creationstore.ReferenceQueries{}
	create, err := creationstore.NewService(txs, time.Now, refs).InputConfigFromEnv(creationstore.InputPorts(txs, refs))
	if err != nil || !create.ExecutionInputConfigured() {
		return application.WorkAppealRepairReceipt{}, errors.New("creation input capability unavailable")
	}
	asset := assets.New(application.AssetsConfig(auth, txs, create), nil, nil, time.Now)
	projects := application.New(txs, billingstore.NewService(txs, time.Now), create, asset, nil, time.Now)
	policy := application.WorkQualityPolicy
	repairs := application.NewMarketingRepairs(txs, projects, policy)
	receipt, err := application.NewWorkAppealRepairs(txs, auth, repairs, policy).Execute(ctx, workspace, authorization)
	if err != nil {
		return application.WorkAppealRepairReceipt{}, errors.New("disposition execution failed")
	}
	return receipt, nil
}

func main() {
	workspace := flag.String("workspace", "", "workspace UUID")
	authorization := flag.String("authorization", "", "registered authorization UUID")
	flag.Parse()
	process, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(process, 30*time.Second)
	defer cancel()
	receipt, err := run(ctx, *workspace, *authorization)
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(receipt)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
