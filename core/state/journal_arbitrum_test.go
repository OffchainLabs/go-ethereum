package state

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestIsZombie(t *testing.T) {
	var nonZombie journalEntry = createObjectChange{}
	if isZombie(nonZombie) {
		t.Error("createObjectChange should not be a zombie")
	}
	var zombie journalEntry = createZombieChange{}
	if !isZombie(zombie) {
		t.Error("createZombieChange should be a zombie")
	}
}

func TestJournalResetClearsZombieEntries(t *testing.T) {
	j := newJournal()
	addr := common.HexToAddress("0x1")
	j.append(createZombieChange{account: &addr})
	if j.zombieEntries[addr] != 1 {
		t.Fatalf("expected 1 zombie entry for %v, got %d", addr, j.zombieEntries[addr])
	}
	j.reset()
	if len(j.zombieEntries) != 0 {
		t.Errorf("zombieEntries must be empty after reset, got %v", j.zombieEntries)
	}
}
