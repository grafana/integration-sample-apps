const target = db.getSiblingDB('loadgen');

// Idempotent safety net in case the seed step did not run.
try { target.events.createIndex({ key: {{ loadgen_index_key }} }); } catch (e) { print('index: ' + e); }

const STATUSES = ['new', 'active', 'done'];
let counter = 0;

// Chunk events exist only behind mongos. A small range-sharded collection
// gives them a chunk to split and move without touching loadgen.events.
const CHUNKS_NS = 'loadgen.chunks';
const sharded = db.hello().msg === 'isdbgrid';
if (sharded) {
  try {
    sh.shardCollection(CHUNKS_NS, { key: 1 });
    if (target.chunks.estimatedDocumentCount() === 0) {
      target.chunks.insertMany(Array.from({ length: 100 }, (_, i) => ({ key: i * 10 })));
    }
  } catch (e) { print('chunks: ' + e); }
}

// Split, merge and move the collection's one chunk -> split and moveChunk
// entries in config.changelog, which the chunk event panels read.
function chunkEvents() {
  const config = db.getSiblingDB('config');
  const uuid = config.collections.findOne({ _id: CHUNKS_NS }).uuid;
  const from = config.chunks.findOne({ uuid: uuid }).shard;
  const to = config.shards.findOne({ _id: { $ne: from } })._id;
  sh.splitAt(CHUNKS_NS, { key: 500 });
  db.adminCommand({ mergeChunks: CHUNKS_NS, bounds: [{ key: MinKey }, { key: MaxKey }] });
  // _waitForDelete clears the moved range on the donor before returning.
  // Without it the next move back waits out the 15 minute orphan cleanup delay.
  db.adminCommand({ moveChunk: CHUNKS_NS, find: { key: 0 }, to: to, _waitForDelete: true });
}

while (true) {
  counter++;

  // Inserts (varied batch size) -> insert opcounters, oplog, document metrics.
  const batch = [];
  const n = 20 + Math.floor(Math.random() * 80);
  for (let i = 0; i < n; i++) {
    batch.push({
      key: Math.floor(Math.random() * 1000000),
      seq: counter,
      value: Math.random() * 1000,
      status: STATUSES[Math.floor(Math.random() * STATUSES.length)],
      payload: 'x'.repeat(256),
      createdAt: new Date(),
    });
  }
  try { target.events.insertMany(batch); } catch (e) { print('insert: ' + e); }

  // Reads (range + count) -> query/getmore opcounters and read latency.
  try {
    target.events.find({ key: { $lt: 500000 } }).limit(200).toArray();
    target.events.countDocuments({ status: 'active' });
  } catch (e) { print('read: ' + e); }

  // Updates -> update opcounters + oplog.
  try {
    target.events.updateMany({ status: 'new' }, { $set: { status: 'active', updatedAt: new Date() } });
  } catch (e) { print('update: ' + e); }

  // Deletes every few cycles -> delete opcounters + keep the collection bounded.
  if (counter % 5 === 0) {
    try {
      const oldIds = target.events.find().sort({ _id: 1 }).limit(500).toArray().map(d => d._id);
      if (oldIds.length) target.events.deleteMany({ _id: { $in: oldIds } });
    } catch (e) { print('delete: ' + e); }
  }

  // About every 2 minutes, so the exporter's 10 minute changelog window always holds events.
  if (sharded && counter % 50 === 0) {
    try { chunkEvents(); } catch (e) { print('chunk events: ' + e); }
  }

  sleep(2000);
}
