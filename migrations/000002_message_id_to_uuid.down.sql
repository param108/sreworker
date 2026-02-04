-- Revert messages.id from UUID back to BIGINT
-- Note: This migration will lose the original BIGINT IDs

-- Step 1: Add new BIGINT column to messages
ALTER TABLE messages ADD COLUMN bigint_id BIGSERIAL;

-- Step 2: Add new BIGINT column to responses
ALTER TABLE responses ADD COLUMN bigint_message_id BIGINT;

-- Step 3: Map UUIDs to new BIGINT IDs
UPDATE responses r 
SET bigint_message_id = m.bigint_id 
FROM messages m 
WHERE r.message_id = m.id;

-- Step 4: Drop old foreign key constraint
ALTER TABLE responses DROP CONSTRAINT IF EXISTS responses_message_id_fkey;

-- Step 5: Drop old columns and rename new ones
ALTER TABLE responses DROP COLUMN message_id;
ALTER TABLE responses RENAME COLUMN bigint_message_id TO message_id;
ALTER TABLE responses ALTER COLUMN message_id SET NOT NULL;

ALTER TABLE messages DROP CONSTRAINT messages_pkey;
ALTER TABLE messages DROP COLUMN id;
ALTER TABLE messages RENAME COLUMN bigint_id TO id;
ALTER TABLE messages ADD PRIMARY KEY (id);

-- Step 6: Recreate foreign key constraint
ALTER TABLE responses 
ADD CONSTRAINT responses_message_id_fkey 
FOREIGN KEY (message_id) REFERENCES messages(id) ON DELETE CASCADE;

-- Step 7: Recreate index
CREATE INDEX IF NOT EXISTS idx_responses_message_id ON responses(message_id);
