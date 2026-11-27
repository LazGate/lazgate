package common

import (
	"context"
	"log"

	agentstore "laz/internal/agent/store"
	transportstore "laz/internal/common/queue"
)

func OpenStores(statePath, transportPath string) (*agentstore.DB, transportstore.Store, func(), error) {
	st, err := agentstore.Open(statePath)
	if err != nil {
		return nil, nil, nil, err
	}
	transport, err := transportstore.OpenSQLite(transportPath)
	if err != nil {
		logCloseError("state_store", st.Close())
		return nil, nil, nil, err
	}
	if err := transport.ResetProcessing(context.Background()); err != nil {
		logCloseError("transport_store", transport.Close())
		logCloseError("state_store", st.Close())
		return nil, nil, nil, err
	}
	return st, transport, func() {
		logCloseError("transport_store", transport.Close())
		logCloseError("state_store", st.Close())
	}, nil
}

func logCloseError(component string, err error) {
	if err != nil {
		log.Printf("component=agent event=close status=error target=%q error=%q", component, err)
	}
}
