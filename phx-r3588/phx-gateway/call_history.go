package main

import (
	"errors"
	"log"
	"sync"
)

const callHistoryFile = "call-history"
const callPageSize = 25

var journal struct {
	sync.Mutex
	rows   []callRecord
	broken bool
	dirty  bool
}

func loadCallHistory() {
	journal.Lock()
	defer journal.Unlock()
	var rows []callRecord
	err := load(callHistoryFile, &rows)
	journal.rows, journal.broken, journal.dirty = nil, err != nil, false
	if err != nil {
		log.Printf("load call history: %v", err)
		return
	}
	journal.rows = rows
}

func flushJournal() {
	if !journal.dirty || journal.broken {
		return
	}
	if err := saveState(callHistoryFile, journal.rows, true); err != nil {
		log.Printf("save call history: %v", err)
		return
	}
	journal.dirty = false
}

func flushCallHistory() {
	journal.Lock()
	defer journal.Unlock()
	flushJournal()
}

func recordCall(record callRecord) {
	journal.Lock()
	defer journal.Unlock()
	journal.rows = append(journal.rows, record)
	journal.dirty = true
	flushJournal()
}

func recentCalls(page int) (rows []callRecord, current, pages int, warning string) {
	journal.Lock()
	defer journal.Unlock()
	count := len(journal.rows)
	pages = max(1, (count+callPageSize-1)/callPageSize)
	current = min(max(0, page), pages-1)
	end := count - current*callPageSize
	start := max(0, end-callPageSize)
	rows = make([]callRecord, 0, end-start)
	for i := end - 1; i >= start; i-- {
		rows = append(rows, journal.rows[i])
	}
	switch {
	case journal.broken:
		warning = "通话记录读取失败"
	case journal.dirty:
		warning = "部分通话记录尚未保存"
	}
	return
}

func clearCalls() error {
	journal.Lock()
	defer journal.Unlock()
	if err := saveState(callHistoryFile, []callRecord{}, true); err != nil {
		log.Printf("clear call history: %v", err)
		return errors.New("清空通话记录失败")
	}
	journal.rows, journal.broken, journal.dirty = nil, false, false
	return nil
}
