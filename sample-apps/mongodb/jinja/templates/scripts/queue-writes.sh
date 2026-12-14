#!/bin/bash
exec mongosh --quiet "{{ mongodb_uri }}" --eval '
  const events = db.getSiblingDB("loadgen").events;
  db.fsyncLock();
  try {
    for (let i = 0; i < 2; i++) {
      (async () => events.insertOne({ key: i, status: "new", createdAt: new Date() }))()
        .catch(e => print("queued insert: " + e));
    }
    print("Holding the write lock for 65 seconds");
    sleep(65000);
  } finally {
    db.fsyncUnlock();
  }
  print("Released the write lock");
  // Let the two inserts finish before the shell exits.
  sleep(2000);
'
