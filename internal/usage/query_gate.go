package usage

import (
	"context"
	"errors"
	"sync/atomic"
)

// A page of the ledger read its blocks first and only then waited for its
// turn to pair them (holdBigBuild), and went on waiting when whoever asked
// had gone: x_iucai's magpie (v0.1.5052) held 4,437 such pages in one
// sample, each with what it had read, and was killed for its memory 12
// times in two days. A page asked for over HTTP now takes a turn before it
// reads anything: queryRunning are worked out at once, queryWaiting more
// wait for a turn, and one past them is told magpie is busy. One whose
// asker goes away while it waits lets go of its place, and never reads.
//
// A page already being worked out when its asker goes is finished: it is
// kept (the next ask of it is answered from memory), and at most
// queryRunning are.

// ErrQueryBusy is the answer to a page asked for while queryRunning are
// being worked out and queryWaiting more wait.
var ErrQueryBusy = errors.New("magpie is working out usage for too many requests at once; ask again in a moment")

const (
	queryRunning = 3
	queryWaiting = 32
)

var (
	queryTurns   = make(chan struct{}, queryRunning)
	queryWaiters atomic.Int32
)

// queryTurn waits for a turn to work a page out, and gives what lets it
// go: ctx's error if ctx ends first, ErrQueryBusy if queryWaiting wait
// already.
func queryTurn(ctx context.Context) (let func(), err error) {
	return takeTurn(ctx, queryTurns, &queryWaiters, queryWaiting)
}

// takeTurn waits for one of turns, beside at most most others waiting
// (counted in waiting), until ctx ends.
func takeTurn(ctx context.Context, turns chan struct{}, waiting *atomic.Int32, most int32) (let func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	let = func() { <-turns }
	select {
	case turns <- struct{}{}:
		return let, nil
	default:
	}
	if waiting.Add(1) > most {
		waiting.Add(-1)
		return nil, ErrQueryBusy
	}
	defer waiting.Add(-1)
	select {
	case turns <- struct{}{}:
		return let, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// QueryPageContext is QueryPage for an asker that may go away (an HTTP
// request's context): it waits for a turn first (queryTurn), and answers
// ctx's error, or ErrQueryBusy, without reading anything.
func QueryPageContext(ctx context.Context, p Period, f Filter, offset, limit int) (RequestPage, error) {
	let, err := queryTurn(ctx)
	if err != nil {
		return RequestPage{}, err
	}
	defer let()
	return QueryPage(p, f, offset, limit), nil
}
