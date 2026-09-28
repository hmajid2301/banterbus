package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n"
	"github.com/jackc/pgx/v5/pgtype"

	"gitlab.com/hmajid2301/banterbus/internal/store/db"
	"gitlab.com/hmajid2301/banterbus/internal/telemetry"
)

type LobbyStore interface {
	CreateRoom(ctx context.Context, arg db.CreateRoomArgs) error
	GetRoomByCode(ctx context.Context, roomCode string) (db.Room, error)
	GetRoomByPlayerID(ctx context.Context, playerID uuid.UUID) (db.Room, error)
	GetAllPlayersInRoom(ctx context.Context, playerID uuid.UUID) ([]db.GetAllPlayersInRoomRow, error)
	JoinRoom(ctx context.Context, arg db.JoinRoomArgs) (db.JoinRoomResult, error)
	ReassignHostPlayer(ctx context.Context, arg db.ReassignHostPlayerParams) (db.Room, error)
	RemovePlayerFromRoom(ctx context.Context, playerID uuid.UUID) (db.RoomsPlayer, error)
	StartGame(ctx context.Context, arg db.StartGameArgs) error
	GetRandomQuestionByRound(ctx context.Context, arg db.GetRandomQuestionByRoundParams) ([]db.GetRandomQuestionByRoundRow, error)
	GetRandomQuestionInGroup(ctx context.Context, arg db.GetRandomQuestionInGroupParams) ([]db.GetRandomQuestionInGroupRow, error)
}

type questionFetcher interface {
	GetRandomQuestionByRound(ctx context.Context, arg db.GetRandomQuestionByRoundParams) ([]db.GetRandomQuestionByRoundRow, error)
	GetRandomQuestionInGroup(ctx context.Context, arg db.GetRandomQuestionInGroupParams) ([]db.GetRandomQuestionInGroupRow, error)
}

type LobbyService struct {
	store         LobbyStore
	randomizer    Randomizer
	defaultLocale string
	metrics       *telemetry.Recorder
}

const MinimumPlayers = 2

var (
	ErrNotEnoughPlayers    = errors.New("not enough players to start the game")
	ErrNicknameExists      = errors.New("nickname already exists in room")
	ErrRoomNotFound        = errors.New("room not found")
	ErrRoomAlreadyStarted  = errors.New("game has already started")
	ErrRoomFinished        = errors.New("game has already finished")
	ErrRoomAbandoned       = errors.New("room is no longer available")
	ErrPlayerAlreadyInRoom = errors.New("player is already in the room")
	ErrPlayerNotInGame     = errors.New("player is not currently in any game")
	ErrInvalidGameType     = errors.New("invalid game type")
)

func NewLobbyService(store LobbyStore, randomizer Randomizer, defaultLocale string) *LobbyService {
	return &LobbyService{
		store:         store,
		randomizer:    randomizer,
		defaultLocale: defaultLocale,
		metrics:       telemetry.NewRecorder(),
	}
}

func (r *LobbyService) Create(
	ctx context.Context,
	gameName string,
	newHostPlayer NewHostPlayer,
) (LobbyCreationResult, error) {
	start := time.Now()
	operation := "lobby_create"

	validGameTypes := []string{"fibbing_it"}
	isValidGame := false
	for _, validType := range validGameTypes {
		if gameName == validType {
			isValidGame = true
			break
		}
	}
	if !isValidGame {

		duration := time.Since(start).Seconds()
		telemetry.RecordOperationDuration(ctx, operation, duration, false)
		telemetry.RecordOperationsTotal(ctx, operation, false)
		return LobbyCreationResult{}, ErrInvalidGameType
	}

	var newPlayerID uuid.UUID
	var err error

	if newHostPlayer.ID != uuid.Nil {
		newPlayerID = newHostPlayer.ID
	} else {
		newPlayerID, err = r.randomizer.GetID()
		if err != nil {
			telemetry.RecordGameLogicError(ctx)
			return LobbyCreationResult{}, fmt.Errorf("failed to generate new player ID: %w", err)
		}
	}
	player := r.getNewPlayer(newHostPlayer.Nickname, newPlayerID)

	var roomCode string
	for {
		roomCode = r.randomizer.GetRoomCode()
		room, err := r.store.GetRoomByCode(ctx, roomCode)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				break
			}

			return LobbyCreationResult{}, err
		}

		if room.RoomState == db.Finished.String() || room.RoomState == db.Abandoned.String() {
			break
		}
	}

	locale := ctxi18n.Locale(ctx).Code().String()
	addPlayer := db.AddPlayerParams{
		ID:       player.ID,
		Avatar:   player.Avatar,
		Nickname: player.Nickname,
		Locale:   pgtype.Text{String: locale},
	}

	roomID, err := r.randomizer.GetID()
	if err != nil {
		return LobbyCreationResult{}, err
	}
	addRoom := db.AddRoomParams{
		ID:         roomID,
		GameName:   gameName,
		RoomCode:   roomCode,
		RoomState:  db.Created.String(),
		HostPlayer: player.ID,
	}

	addRoomPlayer := db.AddRoomPlayerParams{
		RoomID:   addRoom.ID,
		PlayerID: player.ID,
	}

	createRoom := db.CreateRoomArgs{
		Room:       addRoom,
		Player:     addPlayer,
		RoomPlayer: addRoomPlayer,
	}

	err = r.store.CreateRoom(ctx, createRoom)
	if err != nil {
		r.metrics.RecordLobbyOperation(ctx, "create", false)
		return LobbyCreationResult{}, fmt.Errorf("failed to create room: %w", err)
	}

	r.metrics.RecordLobbyOperation(ctx, "create", true)

	lobby := Lobby{
		Code: roomCode,
		Players: []LobbyPlayer{
			{
				ID:       player.ID,
				Nickname: player.Nickname,
				Avatar:   player.Avatar,
				IsReady:  false,
				IsHost:   true,
			},
		},
	}

	duration := time.Since(start).Seconds()
	telemetry.RecordOperationDuration(ctx, operation, duration, true)
	telemetry.RecordOperationsTotal(ctx, operation, true)

	return LobbyCreationResult{
		Lobby:       lobby,
		NewPlayerID: newPlayerID,
	}, nil
}

func (r *LobbyService) Join(
	ctx context.Context,
	roomCode string,
	playerID uuid.UUID,
	nickname string,
) (LobbyJoinResult, error) {
	if nickname == "" {
		return LobbyJoinResult{}, fmt.Errorf("nickname cannot be empty")
	}

	var newPlayerID uuid.UUID
	var err error

	if playerID != uuid.Nil {
		newPlayerID = playerID
	} else {
		newPlayerID, err = r.randomizer.GetID()
		if err != nil {
			return LobbyJoinResult{}, fmt.Errorf("failed to generate new player ID: %w", err)
		}
	}

	existingRoom, err := r.store.GetRoomByPlayerID(ctx, newPlayerID)
	if err == nil && existingRoom.RoomCode != "" {
		return LobbyJoinResult{}, ErrPlayerAlreadyInRoom
	}

	newPlayer := r.getNewPlayer(nickname, newPlayerID)

	result, err := r.store.JoinRoom(ctx, db.JoinRoomArgs{
		RoomCode: roomCode,
		PlayerID: newPlayer.ID,
		Nickname: newPlayer.Nickname,
		Avatar:   newPlayer.Avatar,
	})

	if err != nil {
		r.metrics.RecordLobbyOperation(ctx, "join", false)
		return LobbyJoinResult{}, mapJoinError(err)
	}

	lobby := getLobbyPlayers(result.Players, roomCode)

	r.metrics.RecordLobbyOperation(ctx, "join", true)

	return LobbyJoinResult{
		Lobby:       lobby,
		NewPlayerID: newPlayerID,
	}, nil
}

func mapJoinError(err error) error {
	switch {
	case errors.Is(err, db.ErrRoomNotFound):
		return ErrRoomNotFound
	case errors.Is(err, db.ErrRoomNotCreated):
		return ErrRoomAlreadyStarted
	case errors.Is(err, db.ErrRoomStateFinished):
		return ErrRoomFinished
	case errors.Is(err, db.ErrRoomStateAbandoned):
		return ErrRoomAbandoned
	case errors.Is(err, db.ErrNicknameTaken):
		return ErrNicknameExists
	default:
		return err
	}
}

func (r *LobbyService) HandlePlayerDisconnect(
	ctx context.Context,
	playerID uuid.UUID,
) (Lobby, error) {
	room, err := r.store.GetRoomByPlayerID(ctx, playerID)
	if err != nil {
		return Lobby{}, err
	}

	if room.RoomState != db.Created.String() {
		return Lobby{}, nil
	}

	playersInRoom, err := r.store.GetAllPlayersInRoom(ctx, playerID)
	if err != nil {
		return Lobby{}, err
	}

	hostPlayerID := room.HostPlayer
	if playerID == room.HostPlayer {
		for _, p := range playersInRoom {
			if p.ID != playerID {
				hostPlayerID = p.ID
				break
			}
		}

		if hostPlayerID != playerID {
			_, err = r.store.ReassignHostPlayer(ctx, db.ReassignHostPlayerParams{
				ID:         room.ID,
				HostPlayer: hostPlayerID,
			})
			if err != nil {
				return Lobby{}, err
			}
		}
	}

	_, err = r.store.RemovePlayerFromRoom(ctx, playerID)
	if err != nil {
		return Lobby{}, err
	}

	remainingPlayers := make([]db.GetAllPlayersInRoomRow, 0, len(playersInRoom))
	for _, p := range playersInRoom {
		if p.ID == playerID {
			continue
		}

		p.HostPlayer = hostPlayerID
		remainingPlayers = append(remainingPlayers, p)
	}

	return getLobbyPlayers(remainingPlayers, room.RoomCode), nil
}

func (r *LobbyService) KickPlayer(
	ctx context.Context,
	roomCode string,
	playerID uuid.UUID,
	playerNicknameToKick string,
) (Lobby, uuid.UUID, error) {
	var playerToKickID uuid.UUID
	room, err := r.store.GetRoomByCode(ctx, roomCode)
	if err != nil {
		return Lobby{}, playerToKickID, err
	}

	if room.HostPlayer != playerID {
		return Lobby{}, playerToKickID, errors.New("player is not the host of the room")
	}

	if room.RoomState != db.Created.String() {
		return Lobby{}, playerToKickID, errors.New("room is not in CREATED state")
	}

	playersInRoom, err := r.store.GetAllPlayersInRoom(ctx, playerID)
	if err != nil {
		return Lobby{}, playerToKickID, err
	}

	var removeIndex int
	for i, p := range playersInRoom {
		if p.Nickname == playerNicknameToKick {
			playerToKickID = p.ID
			removeIndex = i
			break
		}
	}

	if playerToKickID == uuid.Nil {
		return Lobby{}, playerToKickID, ErrPlayerNotFound
	}

	playersInRoom = append(playersInRoom[:removeIndex], playersInRoom[removeIndex+1:]...)

	if playerToKickID == room.HostPlayer {
		if len(playersInRoom) > 0 {
			newHostPlayerID := playersInRoom[0].ID
			_, err = r.store.ReassignHostPlayer(ctx, db.ReassignHostPlayerParams{
				ID:         room.ID,
				HostPlayer: newHostPlayerID,
			})
			if err != nil {
				return Lobby{}, playerToKickID, err
			}
		}
	}

	_, err = r.store.RemovePlayerFromRoom(ctx, playerToKickID)
	if err != nil {
		return Lobby{}, playerToKickID, err
	}

	lobby := getLobbyPlayers(playersInRoom, roomCode)
	return lobby, playerToKickID, nil
}

func (r *LobbyService) Start(
	ctx context.Context,
	roomCode string,
	playerID uuid.UUID,
	deadline time.Time,
) (QuestionState, error) {
	var gameStateID uuid.UUID
	room, err := r.store.GetRoomByCode(ctx, roomCode)
	if err != nil {
		return QuestionState{}, err
	}

	if room.HostPlayer != playerID {
		return QuestionState{}, errors.New("player is not the host of the room")
	}

	if room.RoomState != db.Created.String() {
		return QuestionState{}, errors.New("room is not in CREATED state")
	}

	playersInRoom, err := r.store.GetAllPlayersInRoom(ctx, playerID)
	if err != nil {
		return QuestionState{}, err
	}

	if len(playersInRoom) < MinimumPlayers {
		return QuestionState{}, fmt.Errorf("%w: at least %d players are needed to start the game", ErrNotEnoughPlayers, MinimumPlayers)
	}

	for _, player := range playersInRoom {
		if !player.IsReady.Bool {
			return QuestionState{}, fmt.Errorf("not all players are ready: %s", player.ID)
		}
	}

	normalsQuestions, fibberQuestions, err := getQuestions(ctx, r.store, room.GameName, RoundTypeFreeForm, uuid.Nil)
	if err != nil {
		return QuestionState{}, errors.New(err.Error())
	}

	randomFibberLoc := r.randomizer.GetFibberIndex(len(playersInRoom))

	gameStateID, err = r.randomizer.GetID()
	if err != nil {
		return QuestionState{}, err
	}
	err = r.store.StartGame(ctx, db.StartGameArgs{
		GameStateID:       gameStateID,
		RoomID:            room.ID,
		NormalsQuestionID: normalsQuestions[0].QuestionID,
		FibberQuestionID:  fibberQuestions[0].QuestionID,
		Players:           playersInRoom,
		FibberLoc:         randomFibberLoc,
		Deadline:          deadline,
	})
	if err != nil {
		return QuestionState{}, err
	}

	players := []PlayerWithRole{}
	for i, player := range playersInRoom {
		role := NormalRole

		var question string
		for _, localeQuestion := range normalsQuestions {
			if localeQuestion.Locale == player.Locale.String {
				question = localeQuestion.Question
			} else if question == "" && localeQuestion.Locale == r.defaultLocale {
				question = localeQuestion.Question
			}
		}

		if i == randomFibberLoc {
			question = ""
			role = FibberRole
			for _, localeQuestion := range fibberQuestions {
				if localeQuestion.Locale == player.Locale.String {
					question = localeQuestion.Question
				} else if question == "" && localeQuestion.Locale == r.defaultLocale {
					question = localeQuestion.Question
				}
			}
		}

		players = append(players, PlayerWithRole{
			ID:            player.ID,
			Role:          role,
			Question:      question,
			IsAnswerReady: false,
		})
	}

	timeLeft := time.Until(deadline)

	gameState := QuestionState{
		GameStateID: gameStateID,
		Players:     players,
		Round:       1,
		RoundType:   RoundTypeFreeForm,
		Deadline:    timeLeft,
	}
	return gameState, nil
}

func (r *LobbyService) GetRoomState(ctx context.Context, playerID uuid.UUID) (db.RoomState, error) {
	room, err := r.store.GetRoomByPlayerID(ctx, playerID)
	if err != nil {
		if err.Error() == "sql: no rows in result set" || err.Error() == "no rows in result set" {
			return db.Created, ErrPlayerNotInGame
		}
		return db.Created, err
	}

	roomState, err := db.ParseRoomState(room.RoomState)
	return roomState, err
}

func (r *LobbyService) GetLobby(ctx context.Context, playerID uuid.UUID) (Lobby, error) {
	players, err := r.store.GetAllPlayersInRoom(ctx, playerID)
	if err != nil {
		if err.Error() == "sql: no rows in result set" || err.Error() == "no rows in result set" {
			return Lobby{}, ErrPlayerNotInGame
		}
		return Lobby{}, err
	}

	if len(players) == 0 {
		return Lobby{}, errors.New("no players found in room")
	}

	room := getLobbyPlayers(players, players[0].RoomCode)
	return room, err
}

func (r *LobbyService) getNewPlayer(playerNickname string, playerID uuid.UUID) NewPlayer {
	avatar := r.randomizer.GetAvatar(playerNickname)
	newPlayer := NewPlayer{
		ID:       playerID,
		Nickname: playerNickname,
		Avatar:   avatar,
	}
	return newPlayer
}

// TODO: add unit tests for this
func getQuestions(
	ctx context.Context,
	store questionFetcher,
	gameName string,
	roundType string,
	gameStateID uuid.UUID,
) ([]db.GetRandomQuestionByRoundRow, []db.GetRandomQuestionInGroupRow, error) {
	maxRetries := 3

	normalsQuestions, err := store.GetRandomQuestionByRound(ctx, db.GetRandomQuestionByRoundParams{
		GameName:    gameName,
		RoundType:   roundType,
		GameStateID: gameStateID,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get normal questions: %w", err)
	}

	if len(normalsQuestions) == 0 {
		return nil, nil, fmt.Errorf("no normal questions found")
	}

	fibberQuestions, err := store.GetRandomQuestionInGroup(ctx, db.GetRandomQuestionInGroupParams{
		GroupType:          "",
		GroupID:            normalsQuestions[0].GroupID,
		ExcludedQuestionID: normalsQuestions[0].QuestionID,
		RoundType:          roundType,
		GameStateID:        gameStateID,
	})

	if err == sql.ErrNoRows {
		for i := 0; i < maxRetries; i++ {
			newNormals, err := store.GetRandomQuestionByRound(ctx, db.GetRandomQuestionByRoundParams{
				GameName:    gameName,
				RoundType:   roundType,
				GameStateID: gameStateID,
			})
			if err != nil {
				return nil, nil, fmt.Errorf("retry %d: failed to get normal questions: %w", i+1, err)
			}
			if len(newNormals) == 0 {
				continue
			}

			newFibber, err := store.GetRandomQuestionInGroup(ctx, db.GetRandomQuestionInGroupParams{
				GroupType:          "",
				GroupID:            newNormals[0].GroupID,
				ExcludedQuestionID: newNormals[0].QuestionID,
				RoundType:          roundType,
				GameStateID:        gameStateID,
			})

			if err == nil {
				normalsQuestions = newNormals
				fibberQuestions = newFibber
				break
			} else if err == sql.ErrNoRows {
				continue
			}

			return nil, nil, fmt.Errorf("retry %d: failed to get fibber questions: %w", i+1, err)
		}

		if len(fibberQuestions) == 0 {
			return nil, nil, fmt.Errorf("no fibber questions found after %d retries", maxRetries)
		}
	} else if err != nil {
		return nil, nil, fmt.Errorf("initial fibber question fetch failed: %w", err)
	}

	return normalsQuestions, fibberQuestions, nil
}
