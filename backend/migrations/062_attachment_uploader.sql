-- Journal attachments record who uploaded them: owners and parents may add files to a
-- post of another member. Rows from before this migration keep NULL; the personal
-- export attributes those to the post author.
ALTER TABLE attachments ADD COLUMN uploaded_by_user_id BIGINT NULL AFTER post_id;
ALTER TABLE attachments ADD INDEX idx_attachments_uploader (uploaded_by_user_id);
ALTER TABLE attachments
  ADD CONSTRAINT fk_attachments_uploader FOREIGN KEY (uploaded_by_user_id) REFERENCES users(id) ON DELETE SET NULL;
