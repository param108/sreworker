-- Migrate messages.id from BIGINT to UUID

-- Step 1: Add new UUID column to messages
ALTER TABLE messages ADD COLUMN uuid_id UUID DEFAULT gen_random_uuid();

-- Step 2: Generate UUIDs for existing rows
UPDATE messages SET uuid_id = gen_random_uuid() WHERE uuid_id IS NULL;

-- Step 3: Add new UUID column to responses for the foreign key
ALTER TABLE responses ADD COLUMN uuid_message_id UUID;

-- Step 4: Map old message IDs to new UUIDs
UPDATE responses r 
SET uuid_message_id = m.uuid_id 
FROM messages m 
WHERE r.message_id = m.id;

-- Step 5: Drop old foreign key constraint
ALTER TABLE responses DROP CONSTRAINT IF EXISTS responses_message_id_fkey;

-- Step 6: Drop old columns and rename new ones
ALTER TABLE responses DROP COLUMN message_id;
ALTER TABLE responses RENAME COLUMN uuid_message_id TO message_id;
ALTER TABLE responses ALTER COLUMN message_id SET NOT NULL;

ALTER TABLE messages DROP CONSTRAINT messages_pkey;
ALTER TABLE messages DROP COLUMN id;
ALTER TABLE messages RENAME COLUMN uuid_id TO id;
ALTER TABLE messages ALTER COLUMN id SET NOT NULL;
ALTER TABLE messages ALTER COLUMN id SET DEFAULT gen_random_uuid();
ALTER TABLE messages ADD PRIMARY KEY (id);

-- Step 7: Recreate foreign key constraint
ALTER TABLE responses 
ADD CONSTRAINT responses_message_id_fkey 
FOREIGN KEY (message_id) REFERENCES messages(id) ON DELETE CASCADE;

-- Step 8: Recreate index
CREATE INDEX IF NOT EXISTS idx_responses_message_id ON responses(message_id);
