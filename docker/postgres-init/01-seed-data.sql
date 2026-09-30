-- Seed data for banterbus application
-- This script populates the database with initial groups and questions

-- Insert groups
INSERT INTO questions_groups (id, group_name, group_type) VALUES
    ('01945c66-891a-7894-ae92-c18087c73a23'::uuid, 'programming', 'questions'),
    ('01945c66-891c-7942-9a2a-339a62a74800'::uuid, 'horse', 'questions'),
    ('01945c66-891c-7aa2-b6ca-088679706a5b'::uuid, 'colour', 'questions'),
    ('01945c66-891b-7d3e-804c-f2e170b0b0ce'::uuid, 'cat', 'questions'),
    ('01945c66-891c-74d5-9870-7a8777e37588'::uuid, 'bike', 'questions'),
    ('01945c66-891c-7d8a-b404-be384c9515a6'::uuid, 'animal', 'questions'),
    ('01947acd-d953-76d1-881b-247a59906035'::uuid, 'person', 'questions'),
    ('01947acd-d953-76d1-881b-247a59906036'::uuid, 'food', 'questions')
ON CONFLICT (id) DO NOTHING;

-- Insert questions
INSERT INTO questions (id, game_name, round_type, group_id) VALUES
    ('4b1355bb-82de-40c8-8eda-0c634091cc3c'::uuid, 'fibbing_it', 'most_likely', '01947acd-d953-76d1-881b-247a59906035'::uuid),
    ('a91af98c-f989-4e00-aa14-7a34e732519e'::uuid, 'fibbing_it', 'most_likely', '01947acd-d953-76d1-881b-247a59906035'::uuid),
    ('fac6a98f-e3b5-4328-999c-b39fd86657ba'::uuid, 'fibbing_it', 'most_likely', '01947acd-d953-76d1-881b-247a59906035'::uuid),
    ('6b60f097-b714-4f9e-b8cb-de75a7890381'::uuid, 'fibbing_it', 'most_likely', '01945c66-891c-7942-9a2a-339a62a74800'::uuid),
    ('6b60f097-b714-4f9e-b8cb-de75a7890382'::uuid, 'fibbing_it', 'most_likely', '01945c66-891c-7942-9a2a-339a62a74800'::uuid),
    ('93dd56a8-c8a3-4c63-93dc-9d890c4d2b74'::uuid, 'fibbing_it', 'free_form', '01945c66-891a-7894-ae92-c18087c73a23'::uuid),
    ('066e7a8a-b0b7-44d4-b882-582a64151c15'::uuid, 'fibbing_it', 'free_form', '01945c66-891a-7894-ae92-c18087c73a23'::uuid),
    ('654327b9-36a2-4d75-b4bf-d68d19fcfe7c'::uuid, 'fibbing_it', 'free_form', '01945c66-891a-7894-ae92-c18087c73a23'::uuid),
    ('281bc3c7-f55d-4a8a-88cf-4e0d67d2825e'::uuid, 'fibbing_it', 'free_form', '01945c66-891b-7d3e-804c-f2e170b0b0ce'::uuid),
    ('fc1a3c9f-3d98-452e-b77e-c6c7f353176d'::uuid, 'fibbing_it', 'free_form', '01945c66-891b-7d3e-804c-f2e170b0b0ce'::uuid),
    ('393dae17-84fe-449d-ba0f-8c9d320a46e6'::uuid, 'fibbing_it', 'free_form', '01945c66-891b-7d3e-804c-f2e170b0b0ce'::uuid),
    ('393dae17-84fe-449d-ba0f-8c9d320a46e7'::uuid, 'fibbing_it', 'free_form', '01945c66-891b-7d3e-804c-f2e170b0b0ce'::uuid),
    ('8aa9f87f-31d9-4421-aae5-2024ca730348'::uuid, 'fibbing_it', 'free_form', '01945c66-891c-74d5-9870-7a8777e37588'::uuid),
    ('8aa9f87f-31d9-4421-aae5-2024ca730350'::uuid, 'fibbing_it', 'free_form', '01945c66-891c-74d5-9870-7a8777e37588'::uuid),
    ('8aa9f87f-31d9-4421-aae5-2024ca730351'::uuid, 'fibbing_it', 'free_form', '01945c66-891c-74d5-9870-7a8777e37588'::uuid),
    ('8aa9f87f-31d9-4421-aae5-2024ca730352'::uuid, 'fibbing_it', 'free_form', '01945c66-891c-74d5-9870-7a8777e37588'::uuid),
    ('8aa9f87f-31d9-4421-aae5-2024ca730353'::uuid, 'fibbing_it', 'free_form', '01947acd-d953-76d1-881b-247a59906036'::uuid),
    ('8aa9f87f-31d9-4421-aae5-2024ca730354'::uuid, 'fibbing_it', 'free_form', '01947acd-d953-76d1-881b-247a59906036'::uuid),
    ('89b20c84-12ae-444d-ad9c-26f72d3f28ab'::uuid, 'fibbing_it', 'multiple_choice', '01945c66-891c-7942-9a2a-339a62a74800'::uuid),
    ('68ed9133-dc58-41bb-b642-c48470998127'::uuid, 'fibbing_it', 'multiple_choice', '01945c66-891c-7942-9a2a-339a62a74800'::uuid),
    ('e90d613d-2e6c-4331-9204-9b685c0795b7'::uuid, 'fibbing_it', 'multiple_choice', '01945c66-891c-7d8a-b404-be384c9515a6'::uuid),
    ('89deb03f-66be-4265-91e6-dedd9227718a'::uuid, 'fibbing_it', 'multiple_choice', '01945c66-891c-7d8a-b404-be384c9515a6'::uuid)
ON CONFLICT (id) DO NOTHING;

-- Insert question translations
INSERT INTO questions_i18n (id, question, locale, question_id) VALUES
    (gen_random_uuid(), 'to get arrested', 'en-GB', '4b1355bb-82de-40c8-8eda-0c634091cc3c'::uuid),
    (gen_random_uuid(), 'to eat ice-cream from the tub', 'en-GB', 'a91af98c-f989-4e00-aa14-7a34e732519e'::uuid),
    (gen_random_uuid(), 'to fight a police officer', 'en-GB', 'fac6a98f-e3b5-4328-999c-b39fd86657ba'::uuid),
    (gen_random_uuid(), 'to steal a horse', 'en-GB', '6b60f097-b714-4f9e-b8cb-de75a7890381'::uuid),
    (gen_random_uuid(), 'to ride a horse', 'en-GB', '6b60f097-b714-4f9e-b8cb-de75a7890382'::uuid),
    (gen_random_uuid(), 'What do you think about programmers', 'en-GB', '93dd56a8-c8a3-4c63-93dc-9d890c4d2b74'::uuid),
    (gen_random_uuid(), 'What don''t you like about programmers', 'en-GB', '066e7a8a-b0b7-44d4-b882-582a64151c15'::uuid),
    (gen_random_uuid(), 'what don''t you think about programmers', 'en-GB', '654327b9-36a2-4d75-b4bf-d68d19fcfe7c'::uuid),
    (gen_random_uuid(), 'what don''t you think about cats', 'en-GB', '281bc3c7-f55d-4a8a-88cf-4e0d67d2825e'::uuid),
    (gen_random_uuid(), 'what don''t you like about cats', 'en-GB', 'fc1a3c9f-3d98-452e-b77e-c6c7f353176d'::uuid),
    (gen_random_uuid(), 'what do you like about cats', 'en-GB', '393dae17-84fe-449d-ba0f-8c9d320a46e6'::uuid),
    (gen_random_uuid(), 'what do you think about cats', 'en-GB', '393dae17-84fe-449d-ba0f-8c9d320a46e7'::uuid),
    (gen_random_uuid(), 'Favourite bike colour', 'en-GB', '8aa9f87f-31d9-4421-aae5-2024ca730348'::uuid),
    (gen_random_uuid(), 'Who would win in a fight a bike or a car', 'en-GB', '8aa9f87f-31d9-4421-aae5-2024ca730350'::uuid),
    (gen_random_uuid(), 'What color bike do you prefer', 'en-GB', '8aa9f87f-31d9-4421-aae5-2024ca730351'::uuid),
    (gen_random_uuid(), 'How fast can a bike go', 'en-GB', '8aa9f87f-31d9-4421-aae5-2024ca730352'::uuid),
    (gen_random_uuid(), 'What is your favorite food', 'en-GB', '8aa9f87f-31d9-4421-aae5-2024ca730353'::uuid),
    (gen_random_uuid(), 'What food do you dislike', 'en-GB', '8aa9f87f-31d9-4421-aae5-2024ca730354'::uuid),
    (gen_random_uuid(), 'What do you think about camels', 'en-GB', '89b20c84-12ae-444d-ad9c-26f72d3f28ab'::uuid),
    (gen_random_uuid(), 'What do you think about horses', 'en-GB', '68ed9133-dc58-41bb-b642-c48470998127'::uuid),
    (gen_random_uuid(), 'Are cats cute', 'en-GB', 'e90d613d-2e6c-4331-9204-9b685c0795b7'::uuid),
    (gen_random_uuid(), 'Dogs are cuter than cats', 'en-GB', '89deb03f-66be-4265-91e6-dedd9227718a'::uuid)
ON CONFLICT (question_id, locale) DO NOTHING;

-- Dummy questions (more seed data) — appended 2026-09-22

INSERT INTO questions_groups (id, group_name, group_type) VALUES
    ('982bf41e-e957-4225-a0f5-de43fb045fde'::uuid, 'party', 'questions'),
    ('7b47a0fe-893e-45b7-a40f-0eddc97a2f18'::uuid, 'superhero', 'questions'),
    ('48ee98e3-a82e-4d26-92b2-e4927d7ec573'::uuid, 'work', 'questions'),
    ('596eb00a-d770-44c2-b46a-34f300e713d9'::uuid, 'travel', 'questions'),
    ('e27a94c5-939b-493b-ba2d-c3c94ba2d36e'::uuid, 'music', 'questions'),
    ('20af77ce-34bd-4b2b-b0cc-bf66da0de9f0'::uuid, 'holiday', 'questions'),
    ('32923d8f-146d-492a-8d15-234df8e5ec54'::uuid, 'film', 'questions'),
    ('6906c4d9-8194-4c4f-9d46-3967d67d3b7d'::uuid, 'tech', 'questions'),
    ('da4c4db3-50bf-4976-9b45-c07ddbed7437'::uuid, 'food_opinions', 'questions'),
    ('025aec32-07ff-49cf-b8f3-2c42e1829c4a'::uuid, 'animal_opinions', 'questions')
ON CONFLICT (id) DO NOTHING;

INSERT INTO questions (id, game_name, round_type, group_id) VALUES
    ('8b9377ed-8652-4138-8152-2f079c8c2e0a'::uuid, 'fibbing_it', 'most_likely', '982bf41e-e957-4225-a0f5-de43fb045fde'::uuid),
    ('f3be0dea-743c-406d-8a0e-cc96d4b804fb'::uuid, 'fibbing_it', 'most_likely', '982bf41e-e957-4225-a0f5-de43fb045fde'::uuid),
    ('2606d475-ad03-41ab-963e-b72e081fc8bc'::uuid, 'fibbing_it', 'most_likely', '982bf41e-e957-4225-a0f5-de43fb045fde'::uuid),
    ('0d0deafa-8e1e-4630-a9fb-c29b474cfad5'::uuid, 'fibbing_it', 'most_likely', '7b47a0fe-893e-45b7-a40f-0eddc97a2f18'::uuid),
    ('0d00782a-e0d8-42e5-a8c3-3784853e16bd'::uuid, 'fibbing_it', 'most_likely', '7b47a0fe-893e-45b7-a40f-0eddc97a2f18'::uuid),
    ('24f5a592-da65-46b5-b737-17be6fd05832'::uuid, 'fibbing_it', 'most_likely', '7b47a0fe-893e-45b7-a40f-0eddc97a2f18'::uuid),
    ('1c55a469-9d66-4a11-a09e-8e588fe382a4'::uuid, 'fibbing_it', 'most_likely', '48ee98e3-a82e-4d26-92b2-e4927d7ec573'::uuid),
    ('b5482915-2320-46a9-88c1-0c129a79767c'::uuid, 'fibbing_it', 'most_likely', '48ee98e3-a82e-4d26-92b2-e4927d7ec573'::uuid),
    ('66ec714a-fd06-427c-b074-e83cf388f1b9'::uuid, 'fibbing_it', 'most_likely', '48ee98e3-a82e-4d26-92b2-e4927d7ec573'::uuid),
    ('0ab16af5-6a30-4240-9b51-d64f33f897b3'::uuid, 'fibbing_it', 'most_likely', '596eb00a-d770-44c2-b46a-34f300e713d9'::uuid),
    ('a1e3f4de-b8f8-4137-ad2f-a60c65e10a49'::uuid, 'fibbing_it', 'most_likely', '596eb00a-d770-44c2-b46a-34f300e713d9'::uuid),
    ('272db04a-8da5-4130-8281-8843a1a20ac7'::uuid, 'fibbing_it', 'most_likely', '596eb00a-d770-44c2-b46a-34f300e713d9'::uuid),
    ('a707c4c3-84eb-4de2-a013-0430a6e38ee8'::uuid, 'fibbing_it', 'free_form', 'e27a94c5-939b-493b-ba2d-c3c94ba2d36e'::uuid),
    ('054483c0-9b2e-4596-a3a7-02b75b6e9408'::uuid, 'fibbing_it', 'free_form', 'e27a94c5-939b-493b-ba2d-c3c94ba2d36e'::uuid),
    ('305cfab5-3705-4c19-a854-7ea55cf95815'::uuid, 'fibbing_it', 'free_form', 'e27a94c5-939b-493b-ba2d-c3c94ba2d36e'::uuid),
    ('fea72433-0ff5-4130-a34b-11f05436a493'::uuid, 'fibbing_it', 'free_form', '20af77ce-34bd-4b2b-b0cc-bf66da0de9f0'::uuid),
    ('7fbdbdc1-8f2c-42be-89ac-21b1ad6f636c'::uuid, 'fibbing_it', 'free_form', '20af77ce-34bd-4b2b-b0cc-bf66da0de9f0'::uuid),
    ('2141208c-bbe0-4b08-b194-5baed99c0a63'::uuid, 'fibbing_it', 'free_form', '20af77ce-34bd-4b2b-b0cc-bf66da0de9f0'::uuid),
    ('e3cb88f7-857a-4a3d-bac4-ddf1165dec9d'::uuid, 'fibbing_it', 'free_form', '32923d8f-146d-492a-8d15-234df8e5ec54'::uuid),
    ('4ea144a6-cdba-4014-aaeb-6d80a16832ab'::uuid, 'fibbing_it', 'free_form', '32923d8f-146d-492a-8d15-234df8e5ec54'::uuid),
    ('41ca9191-d52b-4fb8-a696-b58fc478ee14'::uuid, 'fibbing_it', 'free_form', '32923d8f-146d-492a-8d15-234df8e5ec54'::uuid),
    ('0903e405-a9ab-4fa0-81ec-3a1eef7ecb03'::uuid, 'fibbing_it', 'free_form', '6906c4d9-8194-4c4f-9d46-3967d67d3b7d'::uuid),
    ('8e06b619-ad6f-4ab4-852f-44cb43b28f58'::uuid, 'fibbing_it', 'free_form', '6906c4d9-8194-4c4f-9d46-3967d67d3b7d'::uuid),
    ('e77fd87a-cd2e-485f-8ad6-491e6e6df322'::uuid, 'fibbing_it', 'free_form', '6906c4d9-8194-4c4f-9d46-3967d67d3b7d'::uuid),
    ('71e16387-fdcc-45f7-810e-51ef10cbf92c'::uuid, 'fibbing_it', 'multiple_choice', 'da4c4db3-50bf-4976-9b45-c07ddbed7437'::uuid),
    ('5dc954b7-b416-4da8-ae22-0e5f5587058c'::uuid, 'fibbing_it', 'multiple_choice', 'da4c4db3-50bf-4976-9b45-c07ddbed7437'::uuid),
    ('b07b7289-011f-4269-8b93-120d8d5241c2'::uuid, 'fibbing_it', 'multiple_choice', 'da4c4db3-50bf-4976-9b45-c07ddbed7437'::uuid),
    ('04e892ae-58f5-49b3-998f-a24afd1ee024'::uuid, 'fibbing_it', 'multiple_choice', '025aec32-07ff-49cf-b8f3-2c42e1829c4a'::uuid),
    ('c4b6e410-ecd7-4793-a78b-71b07bb59d4a'::uuid, 'fibbing_it', 'multiple_choice', '025aec32-07ff-49cf-b8f3-2c42e1829c4a'::uuid),
    ('ef2a3282-024d-4489-942f-01a93c178a32'::uuid, 'fibbing_it', 'multiple_choice', '025aec32-07ff-49cf-b8f3-2c42e1829c4a'::uuid)
ON CONFLICT (id) DO NOTHING;

INSERT INTO questions_i18n (id, question, locale, question_id) VALUES
    (gen_random_uuid(), 'to dance on a table', 'en-GB', '8b9377ed-8652-4138-8152-2f079c8c2e0a'::uuid),
    (gen_random_uuid(), 'to forget their own birthday', 'en-GB', 'f3be0dea-743c-406d-8a0e-cc96d4b804fb'::uuid),
    (gen_random_uuid(), 'to bring a karaoke machine everywhere', 'en-GB', '2606d475-ad03-41ab-963e-b72e081fc8bc'::uuid),
    (gen_random_uuid(), 'to fight a goose and lose', 'en-GB', '0d0deafa-8e1e-4630-a9fb-c29b474cfad5'::uuid),
    (gen_random_uuid(), 'to cry at a sad advert', 'en-GB', '0d00782a-e0d8-42e5-a8c3-3784853e16bd'::uuid),
    (gen_random_uuid(), 'to eat the last slice without asking', 'en-GB', '24f5a592-da65-46b5-b737-17be6fd05832'::uuid),
    (gen_random_uuid(), 'to fall asleep in a meeting', 'en-GB', '1c55a469-9d66-4a11-a09e-8e588fe382a4'::uuid),
    (gen_random_uuid(), 'to reply all with a meme', 'en-GB', 'b5482915-2320-46a9-88c1-0c129a79767c'::uuid),
    (gen_random_uuid(), 'to take credit for someone else''s idea', 'en-GB', '66ec714a-fd06-427c-b074-e83cf388f1b9'::uuid),
    (gen_random_uuid(), 'to miss their flight', 'en-GB', '0ab16af5-6a30-4240-9b51-d64f33f897b3'::uuid),
    (gen_random_uuid(), 'to pack their entire wardrobe for a weekend', 'en-GB', 'a1e3f4de-b8f8-4137-ad2f-a60c65e10a49'::uuid),
    (gen_random_uuid(), 'to get lost in their own city', 'en-GB', '272db04a-8da5-4130-8281-8843a1a20ac7'::uuid),
    (gen_random_uuid(), 'What is the best song ever made', 'en-GB', 'a707c4c3-84eb-4de2-a013-0430a6e38ee8'::uuid),
    (gen_random_uuid(), 'What band would you never see live', 'en-GB', '054483c0-9b2e-4596-a3a7-02b75b6e9408'::uuid),
    (gen_random_uuid(), 'What music do you secretly like', 'en-GB', '305cfab5-3705-4c19-a854-7ea55cf95815'::uuid),
    (gen_random_uuid(), 'What is your dream holiday', 'en-GB', 'fea72433-0ff5-4130-a34b-11f05436a493'::uuid),
    (gen_random_uuid(), 'What was the worst holiday you have had', 'en-GB', '7fbdbdc1-8f2c-42be-89ac-21b1ad6f636c'::uuid),
    (gen_random_uuid(), 'Beach or mountains', 'en-GB', '2141208c-bbe0-4b08-b194-5baed99c0a63'::uuid),
    (gen_random_uuid(), 'What film could you watch on repeat', 'en-GB', 'e3cb88f7-857a-4a3d-bac4-ddf1165dec9d'::uuid),
    (gen_random_uuid(), 'What is the most overrated film', 'en-GB', '4ea144a6-cdba-4014-aaeb-6d80a16832ab'::uuid),
    (gen_random_uuid(), 'What film made you cry', 'en-GB', '41ca9191-d52b-4fb8-a696-b58fc478ee14'::uuid),
    (gen_random_uuid(), 'What app could you not live without', 'en-GB', '0903e405-a9ab-4fa0-81ec-3a1eef7ecb03'::uuid),
    (gen_random_uuid(), 'What is your most useless gadget', 'en-GB', '8e06b619-ad6f-4ab4-852f-44cb43b28f58'::uuid),
    (gen_random_uuid(), 'What piece of tech is overrated', 'en-GB', 'e77fd87a-cd2e-485f-8ad6-491e6e6df322'::uuid),
    (gen_random_uuid(), 'Pineapple belongs on pizza', 'en-GB', '71e16387-fdcc-45f7-810e-51ef10cbf92c'::uuid),
    (gen_random_uuid(), 'Cereal is a soup', 'en-GB', '5dc954b7-b416-4da8-ae22-0e5f5587058c'::uuid),
    (gen_random_uuid(), 'Milk goes in before the cereal', 'en-GB', 'b07b7289-011f-4269-8b93-120d8d5241c2'::uuid),
    (gen_random_uuid(), 'You would rather fight one horse-sized duck than a hundred duck-sized horses', 'en-GB', '04e892ae-58f5-49b3-998f-a24afd1ee024'::uuid),
    (gen_random_uuid(), 'Sleeping with socks on is comfortable', 'en-GB', 'c4b6e410-ecd7-4793-a78b-71b07bb59d4a'::uuid),
    (gen_random_uuid(), 'A hot dog is a sandwich', 'en-GB', 'ef2a3282-024d-4489-942f-01a93c178a32'::uuid)
ON CONFLICT (question_id, locale) DO NOTHING;
