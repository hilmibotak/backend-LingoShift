package models

import "go.mongodb.org/mongo-driver/bson/primitive"

type History struct {
	ID             primitive.ObjectID `bson:"_id,omitempty" json:"id"`
	OriginalText   string             `bson:"originalText" json:"originalText"`
	TranslatedText string             `bson:"translatedText" json:"translatedText"`
	SourceLang     string             `bson:"sourceLang" json:"sourceLang"`
	TargetLang     string             `bson:"targetLang" json:"targetLang"`
}
