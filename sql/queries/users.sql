-- name: CreateUser :one
INSERT INTO users (id, created_at, updated_at, hashed_password, email, is_chirpy_red)
VALUES (
    gen_random_uuid(),
    NOW(),
    NOW(),
    $1,
    $2,
    FALSE
)
RETURNING *;

-- name: ResetUsers :exec
DELETE FROM users;

-- name: UserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: ChangeEmailPW :one
UPDATE users
SET hashed_password = $2, email = $3, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: AddRed :execrows
UPDATE users
SET is_chirpy_red = TRUE, updated_at = CASE
WHEN is_chirpy_red = FALSE THEN NOW()
ELSE updated_at END
WHERE id = $1;