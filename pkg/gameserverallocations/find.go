// Copyright Contributors to Agones a Series of LF Projects, LLC.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package gameserverallocations

import (
	"iter"
	"math/rand"
	"slices"

	"agones.dev/agones/pkg/apis"
	agonesv1 "agones.dev/agones/pkg/apis/agones/v1"
	allocationv1 "agones.dev/agones/pkg/apis/allocation/v1"
)

// findGameServerForAllocation finds an optimal gameserver, given the
// set of preferred and required selectors on the GameServerAllocation. This also returns the index
// that the gameserver was found at in `list`, in case you want to remove it from the list
// Packed: will search list from start to finish
// Distributed: will search in a random order through the list
// It is assumed that all gameservers passed in, are Ready and not being deleted, and are sorted in Packed priority order
func findGameServerForAllocation(gsa *allocationv1.GameServerAllocation, list []*agonesv1.GameServer) (*agonesv1.GameServer, int, error) {
	// packed is forward looping, distributed is random looping
	var loop iter.Seq2[int, *agonesv1.GameServer]
	switch gsa.Spec.Scheduling {
	case apis.Packed:
		loop = slices.All(list)
	case apis.Distributed:
		if len(gsa.Spec.Priorities) == 0 {
			// randomised looping - loop over randomised indices, as we don't want to change the order of
			// the gameserver slice
			loop = func(yield func(int, *agonesv1.GameServer) bool) {
				for _, i := range rand.Perm(len(list)) { //nolint:gosec
					if !yield(i, list[i]) {
						return
					}
				}
			}
		} else {
			// When Priorities are set we do not do randomized looping -- instead choose the game
			// server based on the list of Priorities. (The order in which the game servers were sorted
			// in ListSortedGameServersPriorities.)
			loop = slices.All(list)
		}
	default:
		return nil, -1, errs.Errorf("scheduling strategy of '%s' is not supported", gsa.Spec.Scheduling)
	}

	// convert each selector once, rather than once per gameserver
	matchers := make([]func(*agonesv1.GameServer) bool, len(gsa.Spec.Selectors))
	for i := range gsa.Spec.Selectors {
		matchers[i] = gsa.Spec.Selectors[i].Matcher()
	}

	var found *agonesv1.GameServer
	index := 0
	for i, gs := range loop {
		// once the first selector has a match, there is nothing better to find
		if len(matchers) == 0 {
			break
		}

		// only search the same namespace
		if gs.ObjectMeta.Namespace != gsa.ObjectMeta.Namespace {
			continue
		}

		for j, matches := range matchers {
			if matches(gs) {
				found, index = gs, i
				// from here, only a match on an earlier selector is an improvement
				matchers = matchers[:j]
				break
			}
		}
	}

	if found == nil {
		return nil, 0, ErrNoGameServer
	}
	return found, index, nil
}
